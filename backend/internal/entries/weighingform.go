package entries

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// WeighingFormQuery is the parsed query of GET /api/forms/weighing. Date is
// the zero day when absent (the service defaults it to today); SectionID is
// the nil uuid and Sex empty when absent.
type WeighingFormQuery struct {
	FarmID    uuid.UUID
	Date      timex.Day
	SectionID uuid.UUID
	Sex       dbq.Sex
}

// weighingForm is GET /api/forms/weighing?farmId&date&sectionId&sex.
func (h *Handler) weighingForm(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	q, err := parseWeighingFormQuery(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.WeighingForm(r.Context(), p, q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// parseWeighingFormQuery reads the query: farmId required; date, sectionId
// and sex optional (sex only with sectionId is not required: it is a hint);
// a repeated, malformed or unknown parameter is a 400 VALIDATION issue.
func parseWeighingFormQuery(values url.Values) (WeighingFormQuery, error) {
	var v httpx.Validator
	var q WeighingFormQuery
	if s, ok := requiredParam(&v, values, paramFarmID); ok {
		id, err := uuid.Parse(s)
		if v.Check(err == nil, paramFarmID, httpx.IssueBadType, messages.InvalidData()) {
			q.FarmID = id
		}
	}
	if s, ok := optionalParam(&v, values, paramDate); ok {
		d, err := timex.ParseDay(s)
		if v.Check(err == nil, paramDate, httpx.IssueBadDate, messages.InvalidData()) {
			q.Date = d
		}
	}
	if s, ok := optionalParam(&v, values, paramSectionID); ok {
		id, err := uuid.Parse(s)
		if v.Check(err == nil, paramSectionID, httpx.IssueBadType, messages.InvalidData()) {
			q.SectionID = id
		}
	}
	if s, ok := optionalParam(&v, values, paramSex); ok {
		sex := dbq.Sex(s)
		if v.Check(sex == dbq.SexF || sex == dbq.SexM, paramSex, httpx.IssueOutOfRange, messages.InvalidData()) {
			q.Sex = sex
		}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		switch name {
		case paramFarmID, paramDate, paramSectionID, paramSex:
		default:
			v.Add(name, httpx.IssueUnknownField, messages.InvalidData())
		}
	}
	return q, v.Err()
}

// optionalParam is the one value of parameter name when present; a repeated
// one is a bad_type issue.
func optionalParam(v *httpx.Validator, values url.Values, name string) (string, bool) {
	vals, ok := values[name]
	if !ok {
		return "", false
	}
	if !v.Check(len(vals) == 1, name, httpx.IssueBadType, messages.InvalidData()) {
		return "", false
	}
	return vals[0], true
}

// WeighingForm is the Cântărire form state for p (§7.8). Errors as the Zilnic
// forms: 403 for a viewer or another farm, 400 on `date` for a future day,
// 404 for an unknown farm or a sectionId that is no leaf section of it.
func (s *Service) WeighingForm(ctx context.Context, p auth.Principal, q WeighingFormQuery) (WeighingFormResponse, error) {
	if err := checkWriter(p, q.FarmID); err != nil {
		return WeighingFormResponse{}, err
	}
	if !p.CanSeeFarm(q.FarmID) {
		return WeighingFormResponse{}, httpx.FarmForbidden()
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	if q.Date.IsZero() {
		q.Date = today
	}
	if q.Date.After(today) {
		return WeighingFormResponse{}, httpx.Validation(httpx.Issue{
			Path: paramDate, Code: httpx.IssueOutOfRange, Message: messages.FutureDate(q.Date, today),
		})
	}
	var res WeighingFormResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = BuildWeighingForm(ctx, tx, WeighingFormInput{Principal: p, Query: q, Today: today, Now: now})
		return err
	})
	if errors.Is(err, ErrFormFarmNotFound) {
		return WeighingFormResponse{}, httpx.NotFound()
	}
	return res, err
}

// WeighingFormInput is what BuildWeighingForm reads.
type WeighingFormInput struct {
	Principal auth.Principal
	Query     WeighingFormQuery // Date is set
	Today     timex.Day
	Now       time.Time
}

// BuildWeighingForm builds the form state on db (one read snapshot). It does
// not check the caller's role, farm or date; an unknown farm, or a sectionId
// that is no leaf section of it, is ErrFormFarmNotFound.
func BuildWeighingForm(ctx context.Context, db dbq.DBTX, in WeighingFormInput) (WeighingFormResponse, error) {
	q := in.Query
	head, ok, err := loadWeighingHead(ctx, db, q.FarmID, q.Date)
	if err != nil {
		return WeighingFormResponse{}, err
	}
	if !ok {
		return WeighingFormResponse{}, ErrFormFarmNotFound
	}
	rows, err := dbq.New(db).WeighingFormSections(ctx, dbq.WeighingFormSectionsParams{FarmID: q.FarmID, Day: q.Date})
	if err != nil {
		return WeighingFormResponse{}, fmt.Errorf("entries: weighing form sections: %w", err)
	}
	res := WeighingFormResponse{
		Farm: WeighingFormFarm{ID: head.Row.FarmID, Name: head.Row.FarmName}, Date: q.Date,
		Sections: []WeighingFormSection{}, AsOf: timex.At(in.Now),
	}
	if head.Age != nil {
		sapt := head.SAPT
		res.SAPT = &sapt
	}
	res.LockedReason = weighingLockedReason(in, head)
	var picked *dbq.WeighingFormSectionsRow
	for i, r := range rows {
		if r.SectionID == q.SectionID {
			picked = &rows[i]
		}
		if r.Retired && !sectionHasSex(r, dbq.SexF) && !sectionHasSex(r, dbq.SexM) {
			continue
		}
		res.Sections = append(res.Sections, WeighingFormSection{
			SectionID: r.SectionID, Code: r.Code, HallCode: r.HallCode, Sexes: sectionSexes(r),
			Alive: httpx.SexPair[int]{F: int(r.AliveEndF), M: int(r.AliveEndM)},
		})
	}
	if q.SectionID == uuid.Nil {
		return res, nil
	}
	if picked == nil {
		return WeighingFormResponse{}, ErrFormFarmNotFound
	}
	res.Selected, err = weighingSelected(ctx, db, in, head, *picked)
	if err != nil {
		return WeighingFormResponse{}, err
	}
	return res, nil
}

// weighingLockedReason is why the caller can't save the day, in the save's
// order: a vet on a day other than today, a closed series, an empty farm.
func weighingLockedReason(in WeighingFormInput, head weighingHead) *string {
	var msg string
	switch {
	case in.Principal.Role == auth.Vet && in.Query.Date != in.Today:
		msg = messages.PastDayVet()
	case head.Row.ClosedSeries != "":
		msg = messages.SeriesClosed(head.Row.ClosedSeries)
	case head.Row.CycleID == nil && !head.Row.OpenCycle && head.Row.LastCycleEnd != nil:
		msg = messages.EntryKeysEmptyFarm(head.Row.FarmName, *head.Row.LastCycleEnd)
	default:
		return nil
	}
	return &msg
}

// sectionSexes are the sexes the section holds birds of on the day, F first.
func sectionSexes(r dbq.WeighingFormSectionsRow) []dbq.Sex {
	out := []dbq.Sex{}
	for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
		if sectionHasSex(r, sex) {
			out = append(out, sex)
		}
	}
	return out
}

// weighingSelected is the selection of the picked section: the sex (forced
// for a one-sex section, else the requested one, else F), its guide, the
// previous weighing and the one on the key.
func weighingSelected(ctx context.Context, db dbq.DBTX, in WeighingFormInput, head weighingHead, sec dbq.WeighingFormSectionsRow) (*WeighingSelected, error) {
	q := in.Query
	sexes := sectionSexes(sec)
	sel := &WeighingSelected{SectionID: sec.SectionID, Sex: q.Sex}
	if len(sexes) == 1 {
		sel.Sex, sel.SexFixed = sexes[0], true
		hint := messages.WeighingOneSexHint(sec.Code, sel.Sex)
		sel.SexHint = &hint
	}
	if sel.Sex == "" {
		sel.Sex = dbq.SexF
	}
	if sel.Sex == dbq.SexF {
		sel.Alive = int(sec.AliveEndF)
	} else {
		sel.Alive = int(sec.AliveEndM)
	}
	if head.Age != nil && head.GuideWeek >= 1 {
		guideG := head.guideG(sel.Sex)
		if guideG != nil {
			sel.Guide = &WeighingFormGuide{Week: head.GuideWeek, G: num.Of(*guideG)}
		}
		line := messages.WeighingGuideLine(head.GuideWeek, guideG)
		sel.GuideLine = &line
	}
	qs := dbq.New(db)
	if head.CycleStart != nil {
		prev, err := qs.WeighingPrevious(ctx, dbq.WeighingPreviousParams{
			SectionID: sec.SectionID, Sex: sel.Sex, Day: q.Date, CycleStart: *head.CycleStart,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("entries: weighing previous: %w", err)
		}
		if err == nil {
			label := messages.WeighingPreviousEarlier()
			if q.Date.DaysSince(prev.Date) == 7 {
				label = messages.WeighingPreviousLastWeek()
			}
			sel.Previous = &WeighingPrevious{Date: prev.Date, AvgWeightG: num.Of(prev.AvgWeightG), Label: label}
		}
	}
	held, err := qs.WeighingOnKey(ctx, dbq.WeighingOnKeyParams{SectionID: sec.SectionID, Date: q.Date, Sex: sel.Sex})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("entries: weighing on key: %w", err)
	}
	if err == nil {
		sel.Existing = weighingExisting(in, head, held)
	}
	return sel, nil
}

// weighingExisting is the weighing on the key with the caller's actions. The
// imported one (no author or source migration) has no author, no time and the
// import note. A kind the change routes don't serve has no action.
func weighingExisting(in WeighingFormInput, head weighingHead, h dbq.WeighingOnKeyRow) *WeighingExisting {
	e := &WeighingExisting{
		EntryID: h.EntryID,
		Values: WeighingExistingValues{
			AvgWeightG: num.Of(h.AvgWeightG), CvPct: nullNum(h.CvPct), UniformityPct: nullNum(h.UniformityPct),
			SampleSize: h.SampleSize,
		},
	}
	if h.CreatedBy == nil || h.Source == dbq.RecordSourceMigration || h.Author == nil {
		e.Note = messages.WeighingImportedNote()
	} else {
		at := timex.At(h.CreatedAt)
		e.Author, e.At = h.Author, &at
		e.Note = messages.WeighingExistingNote(*h.Author, in.Query.Date, h.CreatedAt)
	}
	if Served(h.Kind) {
		acts := Actions(in.Principal, EntryMeta{
			FarmIDs: []uuid.UUID{in.Query.FarmID}, CreatedBy: h.CreatedBy, CreatedAt: h.CreatedAt,
			SeriesClosed: head.Row.ClosedSeries != "",
		}, in.Today)
		e.Actions = WeighingExistingActions{Edit: acts.Editable, Correct: acts.Correctable}
	}
	return e
}
