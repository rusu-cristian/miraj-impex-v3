package entries

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/pgerr"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// routeWeighing is the Cântărire create; the runner never shares a
// clientRequestId between routes.
const routeWeighing = "POST /api/entries/weighing"

// constraintWeighingKey is the (section, day, sex) key of a live weighing.
const constraintWeighingKey = "weighing_uq"

// recordTypeWeighing is the S17 chip of a weighing save.
const recordTypeWeighing = "cantarire"

// warnWeightGuide is the W4 warning code (§6.9).
const warnWeightGuide = "WEIGHT_GUIDE"

// weighingSaveRoutes registers the Cântărire create and its form state
// (M9-D1: handler.go's Routes mounts it).
func (h *Handler) weighingSaveRoutes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle("GET /api/forms/weighing", authed.ThenFunc(h.weighingForm))
	mux.Handle(routeWeighing, authed.ThenFunc(h.createWeighing))
}

// createWeighing is POST /api/entries/weighing (§6.9, §7.8, M9-D3): decode
// (64 KiB) → role and farm (checkWriter) → the farm's sections (an owner's
// unknown farm 404) → Validate (level 1) → service. The answer is sent byte
// for byte as the runner encoded it.
func (h *Handler) createWeighing(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	req, err := httpx.Decode[WeighingCreateRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := checkWriter(p, req.FarmID); err != nil { // before any read: no section of another farm leaks
		httpx.WriteError(w, err)
		return
	}
	refs, err := h.svc.WeighingRefs(r.Context(), req.FarmID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var v httpx.Validator
	req.Validate(&v, refs)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.CreateWeighing(r.Context(), p, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteRaw(w, res.Status, res.Body)
}

// WeighingRefs reads what WeighingCreateRequest.Validate needs: the farm's
// sections with their codes and leaf flags. An unknown farm is 404 (only an
// owner gets this far with one); a request without farmId reads nothing.
func (s *Service) WeighingRefs(ctx context.Context, farmID uuid.UUID) (WeighingRefs, error) {
	refs := WeighingRefs{Sections: map[uuid.UUID]SaleSectionRef{}}
	if farmID == uuid.Nil {
		return refs, nil
	}
	rows, err := s.store.Q().SaleSections(ctx, farmID)
	if err != nil {
		return refs, fmt.Errorf("entries: weighing sections: %w", err)
	}
	if len(rows) == 0 {
		return refs, httpx.NotFound()
	}
	for _, r := range rows {
		if r.SectionID != nil && r.Code != nil {
			refs.Sections[*r.SectionID] = SaleSectionRef{Code: *r.Code, Leaf: r.IsLeaf, Retired: r.Retired}
		}
	}
	return refs, nil
}

// CreateWeighing saves one Cântărire (§6.9, §7.8, M9-D3) on the save runner.
// req must have passed Validate (level 1). Inside the transaction, after the
// farm lock and in this order:
//   - a future date → 422 REFUSED (§3.2); a vet on another day than today →
//     403 PAST_DAY_VET; a closed series → 409 SERIES_CLOSED (§3.1);
//   - W1: no birds of that sex in the section at the start or the end of the
//     day → 422 REFUSED; W5: the key is live → 409 ALREADY_ENTERED naming the
//     holder;
//   - W4: |diff| against the guide of SAPT − 1 above tolerance.weight_pct →
//     the WEIGHT_GUIDE warning, and the save goes on;
//   - the entry, its row, one audit row and one entry.created live event.
//
// A weighing moves no birds: no CheckCounts, no counts.changed, no
// ReconcileCycles. A dry run answers 200 {effects: [], warnings, refusals}
// and writes nothing.
func (s *Service) CreateWeighing(ctx context.Context, p auth.Principal, req WeighingCreateRequest) (Result, error) {
	if err := checkWriter(p, req.FarmID); err != nil {
		return Result{}, err
	}
	var code string // the section's code, set by the plan before the insert
	return s.runner.Create(ctx, p, Create{
		Route: routeWeighing, Kind: dbq.EntryKindWeighing, FarmIDs: []uuid.UUID{req.FarmID}, Meta: req.WriteMeta,
		OnConflict: func(ctx context.Context, q *dbq.Queries, ce *pgerr.ConstraintError) error {
			if ce.Constraint != constraintWeighingKey {
				return nil
			}
			held, err := q.WeighingOnKey(ctx, dbq.WeighingOnKeyParams{SectionID: req.SectionID, Date: req.Date, Sex: req.Sex})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // freed meanwhile: the violation stays a 500
			}
			if err != nil {
				return err
			}
			return httpx.AlreadyEntered(held.EntryID, weighingHolderMessage(held, code, req.Sex, req.Date))
		},
	}, func(ctx context.Context, tx *Tx) (Saved, error) {
		return planWeighing(ctx, tx, req, &code)
	})
}

// weighingHolderMessage is the ALREADY_ENTERED sentence of a held key: it
// names the holder's creation time, except for a holder without an author
// (the history import), whose import instant is no time worth naming.
func weighingHolderMessage(h dbq.WeighingOnKeyRow, code string, sex dbq.Sex, day timex.Day) string {
	if h.CreatedBy == nil || h.Source == dbq.RecordSourceMigration {
		return messages.EntryAlreadySaved()
	}
	return messages.WeighingAlreadyEntered(code, sex, day, h.CreatedAt)
}

// weighingHead is the farm context of a weighing on a day: the farm, its
// cycle, the SAPT and the guide weeks the comparison needs.
type weighingHead struct {
	Row          dbq.WeighingContextRow
	SAPT         int              // 0 without a cycle on the day
	GuideWeek    int              // SAPT − 1
	Weeks        *calc.GuideWeeks // the guide's row of GuideWeek; nil without a guide or a week to compare with
	TolerancePct decimal.Decimal  // tolerance.weight_pct
	Age          *calc.SeriesAge  // nil without a cycle on the day
	CycleStart   *timex.Day       // the cycle's start; nil without one
	GuideID      *uuid.UUID       // the cycle's guide snapshot; nil for none
}

// loadWeighingHead reads the farm context of day on db; ok is false for an
// unknown farm. It reads the context row, the settings and, for a cycle with
// a guide, the guide's rows of SAPT − 1.
func loadWeighingHead(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, day timex.Day) (weighingHead, bool, error) {
	row, err := dbq.New(db).WeighingContext(ctx, dbq.WeighingContextParams{FarmID: farmID, Day: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return weighingHead{}, false, nil
	}
	if err != nil {
		return weighingHead{}, false, fmt.Errorf("entries: weighing context: %w", err)
	}
	h := weighingHead{Row: row, CycleStart: row.CycleStart, GuideID: row.GuideID}
	settings, err := calc.ReadAppSettings(ctx, db)
	if err != nil {
		return weighingHead{}, false, err
	}
	h.TolerancePct = settings.ToleranceWeightPct
	if row.CycleID == nil || row.PlacementDate == nil || row.AgeAtPlacementDays == nil {
		return h, true, nil
	}
	age := calc.SeriesAge{PlacementDate: *row.PlacementDate, AgeAtPlacementDays: int(*row.AgeAtPlacementDays)}
	h.Age = &age
	h.SAPT = calc.SAPT(age, day)
	h.GuideWeek = h.SAPT - 1
	if row.GuideID != nil && h.GuideWeek >= 1 {
		weeks, err := calc.ReadGuideWeeks(ctx, db, *row.GuideID, h.GuideWeek, h.GuideWeek)
		if err != nil {
			return weighingHead{}, false, err
		}
		h.Weeks = &weeks
	}
	return h, true, nil
}

// compare is the weighing avg of sex against the guide (§5.10).
func (h weighingHead) compare(avg decimal.Decimal, sex dbq.Sex) calc.WeightComparison {
	return calc.CompareWeight(avg, h.SAPT, h.Weeks, sex, h.TolerancePct)
}

// guideG is the guide's weight of sex at the end of the guide week, nil
// without a guide figure.
func (h weighingHead) guideG(sex dbq.Sex) *decimal.Decimal {
	if h.Weeks == nil || h.GuideWeek < 1 {
		return nil
	}
	return h.Weeks.BodyWeightG(h.GuideWeek, sex)
}

// wireComparison is c as the 201 body has it: diffPct rounded to 2 decimals
// (Q16; the messages show 1).
func wireComparison(c calc.WeightComparison) *WeighingComparison {
	w := &WeighingComparison{SAPT: c.Sapt, GuideWeek: c.GuideWeek}
	if c.GuideG != nil {
		g := num.Of(*c.GuideG)
		w.GuideG = &g
	}
	if c.DiffPct != nil {
		d := num.Of(c.DiffPct.Round(2))
		w.DiffPct = &d
	}
	if c.Status != nil {
		st := string(*c.Status)
		w.Status = &st
	}
	return w
}

// weighingGuideWarning is W4: the comparison is Abatere (|diff| > tolerance
// at full precision). No guide figure → no warning.
func weighingGuideWarning(h weighingHead, c calc.WeightComparison, code string, sex dbq.Sex, avg decimal.Decimal) (httpx.Warning, bool) {
	if c.Status == nil || *c.Status != calc.Abatere || c.GuideG == nil || c.DiffPct == nil {
		return httpx.Warning{}, false
	}
	return httpx.Warning{
		Code: warnWeightGuide, SectionCode: code, Sex: string(sex),
		Message: messages.WeighingGuideWarning(code, sex, avg, *c.DiffPct, *c.GuideG, c.GuideWeek, h.TolerancePct),
	}, true
}

// planWeighing is the form's part of the save (§12.5 last note). It sets
// *code to the section's code once known.
func planWeighing(ctx context.Context, tx *Tx, req WeighingCreateRequest, code *string) (Saved, error) {
	refuse := func(refusals []httpx.Refusal) (Saved, error) {
		if tx.DryRun {
			return Saved{}, tx.Preview(NewDryRun(nil, nil, refusals))
		}
		return Saved{}, httpx.RefusedWith(refusals, nil)
	}
	if req.AvgWeightG == nil { // Validate guarantees it; never insert a row without a weight
		return Saved{}, httpx.Validation(httpx.Issue{Path: "avgWeightG", Code: httpx.IssueRequired, Message: messages.WeighingWeightRequired()})
	}
	avg := req.AvgWeightG.Decimal()
	if req.Date.After(tx.Today) { // §3.2, every role
		return refuse([]httpx.Refusal{{Field: "date", Message: messages.FutureDate(req.Date, tx.Today)}})
	}
	if tx.Principal.Role == auth.Vet && req.Date != tx.Today {
		return Saved{}, httpx.PastDayVet()
	}
	head, ok, err := loadWeighingHead(ctx, tx.Tx, req.FarmID, req.Date)
	if err != nil {
		return Saved{}, err
	}
	if !ok {
		return Saved{}, httpx.NotFound()
	}
	if head.Row.ClosedSeries != "" {
		return Saved{}, httpx.SeriesClosed(head.Row.ClosedSeries)
	}

	// W1: the section holds birds of this sex on the day.
	sections, err := tx.Q.WeighingFormSections(ctx, dbq.WeighingFormSectionsParams{FarmID: req.FarmID, Day: req.Date})
	if err != nil {
		return Saved{}, err
	}
	var sec *dbq.WeighingFormSectionsRow
	for i := range sections {
		if sections[i].SectionID == req.SectionID {
			sec = &sections[i]
		}
	}
	if sec == nil { // a leaf of this farm passed level 1; a section added meanwhile cannot be here
		return Saved{}, httpx.NotFound()
	}
	*code = sec.Code
	if !sectionHasSex(*sec, req.Sex) {
		return refuse([]httpx.Refusal{{
			Field: "sex", SectionCode: sec.Code, Sex: string(req.Sex), Message: messages.WeighingNoBirds(sec.Code, req.Sex, req.Date),
		}})
	}

	// W5: the key is live.
	held, err := tx.Q.WeighingOnKey(ctx, dbq.WeighingOnKeyParams{SectionID: req.SectionID, Date: req.Date, Sex: req.Sex})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, err
	}
	if err == nil {
		msg := weighingHolderMessage(held, sec.Code, req.Sex, req.Date)
		if !tx.DryRun {
			return Saved{}, httpx.AlreadyEntered(held.EntryID, msg)
		}
		return refuse([]httpx.Refusal{{Field: "sectionId", SectionCode: sec.Code, Sex: string(req.Sex), Message: msg}})
	}

	// W4.
	warnings := []httpx.Warning{}
	var cmp *WeighingComparison
	if head.Age != nil {
		c := head.compare(avg, req.Sex)
		cmp = wireComparison(c)
		if w, ok := weighingGuideWarning(head, c, sec.Code, req.Sex, avg); ok {
			warnings = append(warnings, w)
		}
	}
	if tx.DryRun {
		return Saved{}, tx.Preview(NewDryRun(nil, warnings, nil))
	}

	ins, err := tx.InsertEntry(ctx, Header{FarmID: req.FarmID, Date: req.Date})
	if err != nil {
		return Saved{}, err
	}
	if _, err := tx.Q.InsertWeighing(ctx, dbq.InsertWeighingParams{
		EntryID: ins.ID, FarmID: req.FarmID, SectionID: req.SectionID, Date: req.Date, Sex: req.Sex,
		AvgWeightG: avg, CvPct: nullDecimal(req.CvPct), UniformityPct: nullDecimal(req.UniformityPct),
		SampleSize: nullInt32(req.SampleSize),
	}); err != nil {
		return Saved{}, err
	}
	summary := messages.JournalWeighing([]string{sec.Code})
	at := timex.At(tx.Now)
	return Saved{
		Response: WeighingResponse{
			Entry: ins.Ref(), Comparison: cmp, Warnings: warnings,
			Toast: messages.WeighingSaved(sec.Code, req.Sex, avg), AsOf: at,
		},
		Audit: audit.Row{
			Action: dbq.AuditActionCreate, Entity: "entry", EntityID: ins.ID, EntryID: &ins.ID, EntryKind: &ins.Kind,
			RecordTypes: []string{recordTypeWeighing}, FarmIDs: []uuid.UUID{req.FarmID}, RecordDate: &req.Date,
			Summary: &summary, NewValues: weighingAuditRow{
				Section: sec.Code, Sex: req.Sex, AvgWeightG: *req.AvgWeightG, CvPct: req.CvPct,
				UniformityPct: req.UniformityPct, SampleSize: req.SampleSize,
			},
		},
		Events: []live.Event{live.EntryCreated(live.EntryPayload{
			EntryID: ins.ID, Kind: ins.Kind, FarmIDs: []uuid.UUID{req.FarmID}, Dates: []timex.Day{req.Date},
			Sections: []string{sec.Code}, RecordTypes: []string{recordTypeWeighing}, Author: &tx.Principal.Name, At: at,
			Summary: summary,
		})},
	}, nil
}

// sectionHasSex is W1's rule and the form's: the section holds birds of sex
// at the start or at the end of the day.
func sectionHasSex(s dbq.WeighingFormSectionsRow, sex dbq.Sex) bool {
	if sex == dbq.SexF {
		return s.AliveStartF > 0 || s.AliveEndF > 0
	}
	return s.AliveStartM > 0 || s.AliveEndM > 0
}

// nullInt32 is n (a whole number, checked by Validate) as an optional integer
// column.
func nullInt32(n *num.Num) *int32 {
	if n == nil {
		return nil
	}
	v := int32(n.Decimal().IntPart())
	return &v
}
