package entries

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// routeSale is the Vânzare create; the runner never shares a clientRequestId
// between routes.
const routeSale = "POST /api/entries/sale"

// recordTypeSale is the S17 chip of a Vânzare save (M7-D6).
const recordTypeSale = "vanzare"

// saleBirdRow is one bird_event row of a sale in the JSON array of
// SaleInsertBirdEvents: the section, the sex and the negative delta.
type saleBirdRow struct {
	SectionID uuid.UUID `json:"section_id"`
	Sex       dbq.Sex   `json:"sex"`
	Qty       int       `json:"qty"`
}

// checkMover is the access check of a Transfer or a Vânzare create (M7-D5,
// D6): manager and owner may write, anyone else gets 403 FORBIDDEN "Nu ai acces
// la această pagină."; a farm outside the caller's farms is 403 FARM_FORBIDDEN.
// A nil farm id is a level-1 issue of the body, so only the role is checked
// for it.
func checkMover(p auth.Principal, farmIDs ...uuid.UUID) error {
	if !p.Role.In(auth.Manager, auth.Owner) {
		return httpx.NewError(http.StatusForbidden, httpx.CodeForbidden, messages.PageForbidden())
	}
	for _, id := range farmIDs {
		if id != uuid.Nil && !p.CanSeeFarm(id) {
			return httpx.FarmForbidden()
		}
	}
	return nil
}

// saleSaveRoutes registers the Vânzare create (plan M7-D1: handler.go's Routes
// mounts it, T15).
func (h *Handler) saleSaveRoutes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle(routeSale, authed.ThenFunc(h.createSale))
}

// createSale is POST /api/entries/sale (§6.6, §7.8, M7-D6): decode (64 KiB) →
// role and farm (checkMover) → the farm's sections (SaleRefs; an owner's
// unknown farm 404) → Validate (level 1) → service. The answer is sent byte for
// byte as the runner encoded it.
func (h *Handler) createSale(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	req, err := httpx.Decode[SaleCreateRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := checkMover(p, req.FarmID); err != nil { // before any read: no section of another farm leaks
		httpx.WriteError(w, err)
		return
	}
	refs, err := h.svc.SaleRefs(r.Context(), req.FarmID)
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
	res, err := h.svc.CreateSale(r.Context(), p, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteRaw(w, res.Status, res.Body)
}

// SaleRefs reads what SaleCreateRequest.Validate needs: the farm's sections
// with their codes, leaf and retired flags. An unknown farm is 404 NOT_FOUND
// (only an owner gets this far with one; anyone else got FARM_FORBIDDEN from
// checkMover). A nil farmID reads nothing.
func (s *Service) SaleRefs(ctx context.Context, farmID uuid.UUID) (SaleRefs, error) {
	refs := SaleRefs{Sections: map[uuid.UUID]SaleSectionRef{}}
	if farmID == uuid.Nil {
		return refs, nil
	}
	rows, err := s.store.Q().SaleSections(ctx, farmID)
	if err != nil {
		return refs, fmt.Errorf("entries: sale sections: %w", err)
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

// CreateSale saves one Vânzare (§6.6, §7.8, M7-D6) on the save runner. req
// must have passed Validate (level 1). Access is checkMover; inside the
// transaction, after the farm lock, see planSale.
func (s *Service) CreateSale(ctx context.Context, p auth.Principal, req SaleCreateRequest) (Result, error) {
	if err := checkMover(p, req.FarmID); err != nil {
		return Result{}, err
	}
	return s.runner.Create(ctx, p, Create{
		Route: routeSale, Kind: dbq.EntryKindSale, FarmIDs: []uuid.UUID{req.FarmID}, Meta: req.WriteMeta,
	}, func(ctx context.Context, tx *Tx) (Saved, error) {
		return planSale(ctx, tx, req)
	})
}

// planSale is the Vânzare's part of the save (§12.5 last note, M7-D4, D6). Inside
// the transaction, after the farm lock and in this order:
//   - a future date → 422 REFUSED (§3.2); a day inside a cycle of a closed
//     series → 409 SERIES_CLOSED (§3.1);
//   - the farm's birds at the end of the date before the sale (calc.ReadFarmDay);
//   - the entry, then one negative bird_event row per section and sex with a
//     count (a 0 writes none);
//   - §6.1 on the rows written (Tx.CheckCounts, M7-D4): every pair below 0 →
//     422 REFUSED with the field and the banner (SaleOverAlive, SaleRefused);
//   - the emptying check: the farm's birds go from more than 0 to 0 at the end
//     of the date. Without confirmEmptiesFarm a save answers 409
//     CONFIRM_REQUIRED with the Dialog (Q6); a dry run carries it as confirm;
//   - Tx.Reconcile for the farm (the cycle changes, M7-D3).
//
// A dry run answers 200 MoveDryRun with its effects (moveFarmEffects), the
// refusals and the confirm, rolled back. A save answers the MoveWriteResponse:
// the effects, the farm's birds at the end of today and the Toast.
func planSale(ctx context.Context, tx *Tx, req SaleCreateRequest) (Saved, error) {
	v := req.SaleValues
	refuse := func(refusals []httpx.Refusal, banner string) (Saved, error) {
		if tx.DryRun {
			return Saved{}, tx.Preview(NewMoveDryRun(nil, nil, nil, refusals, nil))
		}
		return Saved{}, httpx.Refused(banner, refusals, nil)
	}
	if v.Date.After(tx.Today) { // §3.2, every role
		msg := messages.FutureDate(v.Date, tx.Today)
		return refuse([]httpx.Refusal{{Field: "date", Message: msg}}, msg)
	}
	fc, err := tx.Q.SaleFarmContext(ctx, dbq.SaleFarmContextParams{FarmID: v.FarmID, Day: v.Date})
	if errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, httpx.NotFound()
	}
	if err != nil {
		return Saved{}, fmt.Errorf("entries: sale context: %w", err)
	}
	if fc.ClosedSeries != "" {
		return Saved{}, httpx.SeriesClosed(fc.ClosedSeries)
	}
	secs, err := tx.Q.SaleSections(ctx, v.FarmID)
	if err != nil {
		return Saved{}, fmt.Errorf("entries: sale sections: %w", err)
	}
	codes := make(map[uuid.UUID]string, len(secs))
	for _, s := range secs {
		if s.SectionID != nil && s.Code != nil {
			codes[*s.SectionID] = *s.Code
		}
	}
	before, err := calc.ReadFarmDay(ctx, tx.Tx, v.FarmID, v.Date)
	if err != nil {
		return Saved{}, err
	}

	// The rows the sale writes: a sex with a count above 0 (a 0 writes none).
	var (
		birds    []saleBirdRow
		written  []saleAuditRow
		sections []string // the codes of the written sections, in request order
		affected []ledger.SectionSex
		fieldOf  = map[ledger.SectionSex]string{}
		typedOf  = map[ledger.SectionSex]int{}
		soldF    int
		soldM    int
	)
	for i, row := range v.Rows {
		code := codes[row.SectionID]
		ar := saleAuditRow{SectionID: row.SectionID, Section: code}
		wrote := false
		for _, c := range []struct {
			sex dbq.Sex
			n   *num.Num
		}{{dbq.SexF, row.F}, {dbq.SexM, row.M}} {
			if c.n == nil {
				continue
			}
			n := int(c.n.Decimal().IntPart()) // Validate: integral, ≥ 0, within int32
			if n == 0 {
				continue
			}
			k := ledger.SectionSex{SectionID: row.SectionID, Sex: c.sex}
			affected = append(affected, k)
			fieldOf[k] = "rows[" + strconv.Itoa(i) + "]." + string(c.sex)
			typedOf[k] = n
			birds = append(birds, saleBirdRow{SectionID: row.SectionID, Sex: c.sex, Qty: -n})
			val := n
			if c.sex == dbq.SexF {
				ar.F = &val
				soldF += n
			} else {
				ar.M = &val
				soldM += n
			}
			wrote = true
		}
		if wrote {
			written = append(written, ar)
			sections = append(sections, code)
		}
	}
	if len(birds) == 0 { // Validate guarantees a count above 0
		return Saved{}, httpx.Validation(httpx.Issue{Path: "rows", Code: httpx.IssueOutOfRange, Message: messages.SaleNothing()})
	}

	ins, err := tx.InsertEntry(ctx, Header{FarmID: v.FarmID, Date: v.Date, Buyer: v.buyer(), Note: v.note()})
	if err != nil {
		return Saved{}, err
	}
	rows, err := jsonRows(birds)
	if err != nil {
		return Saved{}, err
	}
	if err := tx.Q.SaleInsertBirdEvents(ctx, dbq.SaleInsertBirdEventsParams{
		EntryID: ins.ID, FarmID: v.FarmID, Date: v.Date, Rows: rows,
	}); err != nil {
		return Saved{}, err
	}

	// §6.1 after the rows: every pair the sale took below 0 from the date on (D4).
	bad, err := tx.CheckCounts(ctx, affected, v.Date)
	if err != nil {
		return Saved{}, err
	}
	if len(bad) > 0 {
		refusals := make([]httpx.Refusal, len(bad))
		for i, n := range bad {
			k := ledger.SectionSex{SectionID: n.SectionID, Sex: n.Sex}
			typed := typedOf[k]
			alive := typed + n.MinAliveEnd // the most the field may hold (M7-D4)
			refusals[i] = httpx.Refusal{
				Field: fieldOf[k], SectionCode: n.Code, Sex: string(n.Sex), Max: &alive,
				FirstNegativeDate: &n.FirstDate, LastNegativeDate: &n.LastDate, MinAliveEnd: &n.MinAliveEnd,
				Message: messages.SaleOverAlive(n.Code, n.Sex, typed, alive, n.MinDate),
			}
		}
		b := bad[0]
		return refuse(refusals, messages.SaleRefused(fc.FarmName, b.Code, b.Sex, b.FirstAliveEnd, b.FirstDate))
	}

	after, err := calc.ReadFarmDay(ctx, tx.Tx, v.FarmID, v.Date)
	if err != nil {
		return Saved{}, err
	}
	emptied := before.AliveEnd.F+before.AliveEnd.M > 0 && after.AliveEnd.F+after.AliveEnd.M == 0
	var confirm *httpx.Dialog
	if emptied && !req.ConfirmEmptiesFarm {
		d := httpx.Dialog{Title: messages.SaleConfirmTitle(fc.FarmName), Body: messages.SaleConfirmBody(fc.FarmName, v.Date, soldF, soldM)}
		if !tx.DryRun {
			return Saved{}, httpx.ConfirmRequired(d.Title, d)
		}
		confirm = &d
	}

	changes, refusals, err := tx.Reconcile(ctx, []uuid.UUID{v.FarmID}, v.Date, messages.ActionSave)
	if err != nil {
		return Saved{}, err
	}
	if len(refusals) > 0 {
		return refuse(refusals, refusals[0].Message)
	}
	sapt, err := saleSAPT(ctx, tx, v.FarmID, v.Date)
	if err != nil {
		return Saved{}, err
	}
	farm := MoveFarm{ID: v.FarmID, Name: fc.FarmName, Lost: true, After: after.AliveEnd, SAPT: sapt}
	effects := moveFarmEffects([]MoveFarm{farm}, changes)
	if tx.DryRun {
		return Saved{}, tx.Preview(NewMoveDryRun(effects, nil, nil, nil, confirm))
	}

	day, err := calc.ReadFarmDay(ctx, tx.Tx, v.FarmID, tx.Today) // the farm's birds at the end of today, after the save
	if err != nil {
		return Saved{}, err
	}
	alive := httpx.SexPair[int]{F: day.AliveEnd.F, M: day.AliveEnd.M}
	closed := false
	for _, c := range changes {
		if c.Kind == ledger.CycleClose {
			closed = true
		}
	}
	date := v.Date
	types := []string{recordTypeSale}
	summary := messages.JournalSale(sections)
	at := timex.At(tx.Now)
	return Saved{
		Response: MoveWriteResponse{
			Entry: ins.Ref(), Effects: effects, Warnings: []httpx.Warning{},
			Toast: messages.SaleSaved(soldF, soldM, fc.FarmName, closed), Alive: &alive, AsOf: at,
		},
		Audit: audit.Row{
			Action: dbq.AuditActionCreate, Entity: "entry", EntityID: ins.ID, EntryID: &ins.ID, EntryKind: &ins.Kind,
			RecordTypes: types, FarmIDs: []uuid.UUID{v.FarmID}, RecordDate: &date, Summary: &summary,
			NewValues: saleAuditValues{FarmID: v.FarmID, Date: date, Buyer: v.buyer(), Note: v.note(), Rows: written},
		},
		Events: []live.Event{
			live.EntryCreated(live.EntryPayload{
				EntryID: ins.ID, Kind: ins.Kind, FarmIDs: []uuid.UUID{v.FarmID}, Dates: []timex.Day{date},
				Sections: sections, RecordTypes: types, Author: &tx.Principal.Name, At: at, Summary: summary,
			}),
			live.CountsChanged(v.FarmID, date, sections, alive),
		},
	}, nil
}

// saleSAPT is the SAPT of the farm's cycle on day (§5.1) for the "continuă"
// effect line. A day with no cycle covering it gives 0 (no line names a cycle
// then).
func saleSAPT(ctx context.Context, tx *Tx, farmID uuid.UUID, day timex.Day) (int, error) {
	c, err := calc.CycleAt(ctx, tx.Tx, farmID, day)
	if errors.Is(err, calc.ErrNoCycle) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return calc.SAPT(c.Age, day), nil
}
