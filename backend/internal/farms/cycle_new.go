package farms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// cycleRoutes registers POST /api/farms/{id}/cycles on mux behind authed (§7.9):
// manager and owner. The role check runs before the body is read, so a vet or
// a viewer gets 403 FORBIDDEN without it. Routes mounts it (M7 T15).
func (h *Handler) cycleRoutes(mux httpx.Router, authed httpx.Chain) {
	writes := authed.Append(auth.RequireRole(auth.Manager, auth.Owner))
	mux.Handle("POST /api/farms/{id}/cycles", writes.ThenFunc(h.newCycle))
}

// newCycle is POST /api/farms/{id}/cycles: the path id (malformed → 400 on
// id) → the farm's access (403 FARM_FORBIDDEN) → decode → Validate → service.
func (h *Handler) newCycle(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	farmID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, httpx.Validation(httpx.Issue{Path: "id", Code: httpx.IssueBadType, Message: messages.InvalidData()}))
		return
	}
	if err := checkCycleWriter(p, farmID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	req, err := httpx.Decode[CycleNewRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := httpx.Validate(req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.NewCycle(r.Context(), p, farmID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteRaw(w, res.Status, res.Body)
}

// checkCycleWriter is the access check of a manual cycle (§3.3, §7.9): the
// manager and the owner only (anyone else 403 FORBIDDEN "Nu ai acces la această
// pagină."), on a farm the caller sees (else 403 FARM_FORBIDDEN).
func checkCycleWriter(p auth.Principal, farmID uuid.UUID) error {
	if !p.Role.In(auth.Manager, auth.Owner) {
		return httpx.NewError(http.StatusForbidden, httpx.CodeForbidden, messages.PageForbidden())
	}
	if !p.CanSeeFarm(farmID) {
		return httpx.FarmForbidden()
	}
	return nil
}

// NewCycle starts a manual cycle on req.Date at farmID for p (§6.4 C3–C4,
// §7.9, D201; M7-D9). One transaction: the farm lock, the clock, the level-2
// checks (planNewCycle), then the writes: the open cycle closed on the day
// before the start (ended_by manual), the manual cycle inserted, one
// cycle_start audit row, and cycle.closed and cycle.opened live events.
//
// Errors: 404 NOT_FOUND for an owner's unknown farm; 400 on seriesId (unknown,
// or absent with no open cycle) and on guideId (unknown); 409 SERIES_CLOSED for
// a closed series. A refusal (future date, too early, a guide of the other
// type, a series that already has an open cycle here) is 422 REFUSED with its
// field in refusals[0].field; a dry run answers it in a 200 body instead. A dry
// run answers 200 {effects, warnings, refusals} and rolls back; a save answers
// 201 CycleNewResponse. The Result is encoded once, inside the transaction.
func (s *Service) NewCycle(ctx context.Context, p auth.Principal, farmID uuid.UUID, req CycleNewRequest) (entries.Result, error) {
	if err := checkCycleWriter(p, farmID); err != nil {
		return entries.Result{}, err
	}
	var res entries.Result
	err := s.store.InTx(ctx, func(tx db.Tx) error {
		if err := ledger.LockFarms(ctx, tx.Q, farmID); err != nil {
			return fmt.Errorf("farms: cycle lock: %w", err)
		}
		// The clock is read once the lock is held (as the entry saves do).
		now := s.clock.Now()
		plan, refusal, err := planNewCycle(ctx, tx.Q, farmID, req, timex.DayOf(now))
		if err != nil {
			return err
		}
		if refusal != nil {
			if !req.DryRun {
				return httpx.RefusedWith([]httpx.Refusal{*refusal}, nil)
			}
			if err := encodeAnswer(&res, http.StatusOK, entries.NewDryRun(nil, nil, []httpx.Refusal{*refusal})); err != nil {
				return err
			}
			return db.ErrRollback
		}
		resp, err := applyNewCycle(ctx, tx, p, farmID, req, plan, now)
		if err != nil {
			return err
		}
		if req.DryRun {
			if err := encodeAnswer(&res, http.StatusOK, entries.NewDryRun(resp.Effects, nil, nil)); err != nil {
				return err
			}
			return db.ErrRollback
		}
		return encodeAnswer(&res, http.StatusCreated, resp)
	})
	if err != nil {
		return entries.Result{}, err
	}
	return res, nil
}

// newCyclePlan is what the level-2 checks of a manual start read: the farm,
// its open cycle (nil when it has none), the series the new cycle starts in
// and the guide the caller chose (nil: none).
type newCyclePlan struct {
	farm   dbq.CyclesFarmRow
	open   *dbq.CyclesOpenRow
	series dbq.CyclesSeriesRow
	guide  *dbq.CyclesGuideRow
}

// planNewCycle runs the level-2 checks of a manual start in the order of
// M7-D9 and reads what the writes need. It returns a refusal (422) for the
// checks a dry run answers in its body, and an error for the others (404,
// 400, 409) and for database failures. Nothing is written here.
func planNewCycle(ctx context.Context, q *dbq.Queries, farmID uuid.UUID, req CycleNewRequest, today timex.Day) (newCyclePlan, *httpx.Refusal, error) {
	var plan newCyclePlan
	if req.Date == nil { // Validate guarantees it
		return plan, nil, httpx.Validation(httpx.Issue{Path: "date", Code: httpx.IssueRequired, Message: messages.InvalidData()})
	}
	farm, err := q.CyclesFarm(ctx, farmID)
	if errors.Is(err, pgx.ErrNoRows) {
		return plan, nil, httpx.NotFound()
	}
	if err != nil {
		return plan, nil, fmt.Errorf("farms: cycle farm: %w", err)
	}
	plan.farm = farm
	date := *req.Date
	if date.After(today) {
		return plan, &httpx.Refusal{Field: "date", Message: messages.FutureDate(date, today)}, nil
	}

	open, err := q.CyclesOpen(ctx, farmID)
	switch {
	case err == nil:
		plan.open = &open
	case !errors.Is(err, pgx.ErrNoRows):
		return plan, nil, fmt.Errorf("farms: cycle open: %w", err)
	}

	var seriesID uuid.UUID
	switch {
	case req.SeriesID != nil:
		seriesID = *req.SeriesID
	case plan.open != nil:
		seriesID = plan.open.SeriesID
	default: // no open cycle to take the series from (D201)
		return plan, nil, httpx.Validation(httpx.Issue{Path: "seriesId", Code: httpx.IssueRequired, Message: messages.InvalidData()})
	}
	series, err := q.CyclesSeries(ctx, seriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		return plan, nil, httpx.Validation(httpx.Issue{Path: "seriesId", Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	}
	if err != nil {
		return plan, nil, fmt.Errorf("farms: cycle series: %w", err)
	}
	if series.Status == dbq.SeriesStatusClosed {
		return plan, nil, httpx.SeriesClosed(series.Name)
	}
	plan.series = series

	if req.GuideID != nil {
		guide, err := q.CyclesGuide(ctx, *req.GuideID)
		if errors.Is(err, pgx.ErrNoRows) {
			return plan, nil, httpx.Validation(httpx.Issue{Path: "guideId", Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
		}
		if err != nil {
			return plan, nil, fmt.Errorf("farms: cycle guide: %w", err)
		}
		// Checked here, before the database's type trigger (23514) would.
		if guide.Type != farm.Type {
			return plan, &httpx.Refusal{Field: "guideId", Message: messages.GuideWrongType(guide.Name, guide.Type, farm.Name, farm.Type)}, nil
		}
		plan.guide = &guide
	}

	earliest, err := cycleEarliest(ctx, q, farmID, plan.open, today)
	if err != nil {
		return plan, nil, err
	}
	if earliest != nil && date.Before(*earliest) {
		return plan, &httpx.Refusal{Field: "date", Message: messages.CycleStartTooEarly(*earliest)}, nil
	}

	// §7.9 "already has an open cycle at this farm", kept literally (Q11): the
	// open cycle being closed is excluded, so with one open cycle per farm
	// this does not refuse.
	except := uuid.Nil
	if plan.open != nil {
		except = plan.open.ID
	}
	taken, err := q.CyclesSeriesOpenAt(ctx, dbq.CyclesSeriesOpenAtParams{SeriesID: seriesID, FarmID: farmID, ExceptID: except})
	if err != nil {
		return plan, nil, fmt.Errorf("farms: cycle series open: %w", err)
	}
	if taken {
		return plan, &httpx.Refusal{Field: "seriesId", Message: messages.SeriesHasOpenCycle(series.Name, farm.Name)}, nil
	}
	return plan, nil, nil
}

// cycleEarliest is the earliest day a manual start may take (M7-D9, Q11): with
// an open cycle, the later of its latest live record of the farm (bird count,
// eggs, feed, weighing, dated in the open cycle up to today) and its start
// + 1; without one, the latest cycle's end + 1. Nil when the farm has no
// bound (it never had a cycle).
func cycleEarliest(ctx context.Context, q *dbq.Queries, farmID uuid.UUID, open *dbq.CyclesOpenRow, today timex.Day) (*timex.Day, error) {
	if open != nil {
		e := open.StartDate.AddDays(1)
		last, err := q.CyclesLastRecord(ctx, dbq.CyclesLastRecordParams{FarmID: farmID, FromDay: open.StartDate, ToDay: today})
		switch {
		case err == nil:
			if last.After(e) {
				e = last
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, fmt.Errorf("farms: cycle last record: %w", err)
		}
		return &e, nil
	}
	latest, err := q.CyclesLatest(ctx, farmID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("farms: cycle latest: %w", err)
	case latest.EndDate == nil: // not reachable without an open cycle
		return nil, nil
	}
	e := latest.EndDate.AddDays(1)
	return &e, nil
}

// applyNewCycle writes a checked manual start (the writes of NewCycle) and
// returns its answer: the effects, the toast and the 201 body. A dry run uses
// its effects and rolls the writes back.
func applyNewCycle(ctx context.Context, tx db.Tx, p auth.Principal, farmID uuid.UUID, req CycleNewRequest,
	plan newCyclePlan, now time.Time) (CycleNewResponse, error) {
	date := *req.Date
	reason := req.reason()
	sapt := calc.SAPT(seriesAge(plan.series.PlacementDate, plan.series.AgeAtPlacementDays), date)

	var closed *ClosedCycle
	var closedID *uuid.UUID
	var endDate *timex.Day
	var events []live.Event
	var closedSapt int
	if plan.open != nil {
		id := plan.open.ID
		end := date.AddDays(-1)
		if err := tx.Q.CyclesCloseManual(ctx, dbq.CyclesCloseManualParams{EndDate: end, CycleID: id}); err != nil {
			return CycleNewResponse{}, fmt.Errorf("farms: close cycle: %w", err)
		}
		closed = &ClosedCycle{ID: id, EndDate: end}
		closedID, endDate = &id, &end
		closedSapt = calc.SAPT(seriesAge(plan.open.PlacementDate, plan.open.AgeAtPlacementDays), date)
		events = append(events, live.CycleEvent(live.TypeCycleClosed, live.CyclePayload{
			CycleID: id, FarmID: farmID, SeriesID: plan.open.SeriesID, Date: date, Sapt: closedSapt,
		}))
	}

	newID, err := tx.Q.CyclesInsertManual(ctx, dbq.CyclesInsertManualParams{
		SeriesID: plan.series.ID, FarmID: farmID, GuideID: req.GuideID, StartDate: date,
		StartReason: reason, CreatedBy: p.UserID, CreatedAt: now,
	})
	if err != nil {
		return CycleNewResponse{}, fmt.Errorf("farms: insert cycle: %w", err)
	}
	summary := messages.JournalCycleStart(plan.series.Name)
	if err := audit.Write(ctx, tx.Q, audit.Row{
		At: now, UserID: &p.UserID, Action: dbq.AuditActionCycleStart, Entity: "cycle", EntityID: newID,
		RecordTypes: []string{"ciclu"}, FarmIDs: []uuid.UUID{farmID}, RecordDate: &date, Reason: &reason, Summary: &summary,
		OldValues: cycleStartOld{ClosedCycleID: closedID, EndDate: endDate},
		NewValues: cycleStartNew{CycleID: newID, SeriesID: plan.series.ID, StartDate: date, GuideID: req.GuideID},
	}); err != nil {
		return CycleNewResponse{}, err
	}
	events = append(events, live.CycleEvent(live.TypeCycleOpened, live.CyclePayload{
		CycleID: newID, FarmID: farmID, SeriesID: plan.series.ID, Date: date, Sapt: sapt,
	}))
	if err := live.Emit(ctx, tx.Q, events...); err != nil {
		return CycleNewResponse{}, err
	}

	var guide *GuideRef
	var guideName *string
	if plan.guide != nil {
		guide = &GuideRef{ID: plan.guide.ID, Name: plan.guide.Name}
		guideName = &plan.guide.Name
	}
	effects := []entries.Effect{{
		Farm: plan.farm.Name, Line: messages.CycleNewLine(plan.farm.Name, plan.series.Name, sapt, date),
		Sub: messages.CycleNewHint(sapt, date), Cycle: "open",
	}}
	if plan.open != nil {
		effects = append(effects, entries.Effect{
			Farm: plan.farm.Name, Line: messages.CycleCloseNote(closedSapt, date), Cycle: "close",
		})
	}
	return CycleNewResponse{
		Cycle: CycleNewCycle{
			ID: newID, Series: SeriesRef{ID: plan.series.ID, Name: plan.series.Name}, StartDate: date, Sapt: sapt, Guide: guide,
		},
		Closed:  closed,
		Effects: effects,
		Toast:   messages.CycleNewToast(plan.farm.Name, plan.series.Name, sapt, date, guideName),
		AsOf:    timex.At(now),
	}, nil
}

// seriesAge is a series' age parameters (§5.1) as calc takes them.
func seriesAge(placement timex.Day, ageAtPlacementDays int32) calc.SeriesAge {
	return calc.SeriesAge{PlacementDate: placement, AgeAtPlacementDays: int(ageAtPlacementDays)}
}

// encodeAnswer encodes v as the status-coded answer of the transaction into
// out (the entries Result: sent byte for byte by httpx.WriteRaw).
func encodeAnswer(out *entries.Result, status int, v any) error {
	body, err := httpx.Marshal(v)
	if err != nil {
		return fmt.Errorf("farms: encode answer: %w", err)
	}
	*out = entries.Result{Status: status, Body: body}
	return nil
}
