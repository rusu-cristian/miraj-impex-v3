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
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Guide change, PATCH /api/cycles/{id}/guide (SPEC §6.4 C5, §7.9; M7 D10,
// Q12). Manager or owner on the cycle's farm. Inside one transaction, after
// the farm lock (ledger.LockFarms): a closed series → 409 SERIES_CLOSED; a
// cycle that is not open → 422 "Ghidul se schimbă doar pentru ciclul
// deschis."; an unknown guide → 400 on guideId; the same guide → 200 with no
// audit row and no event; a guide of the other farm type → 422 (C5). Then
// the cycle's guide, one cycle_guide_change audit row (the caller, no Motiv)
// and one cycle.guide_changed live event.

// recordTypeCycle is the S17 chip of a cycle audit row (§4.10).
const recordTypeCycle = "ciclu"

// entityCycle is the audit entity of a cycle row.
const entityCycle = "cycle"

// GuideChangeRequest is the body of PATCH /api/cycles/{id}/guide (§7.9): the
// new guide, or null for "fără ghid". Absent is refused; the other members
// are refused by the decoder.
type GuideChangeRequest struct {
	GuideID httpx.Optional[uuid.UUID] `json:"guideId"`
}

// Validate is the level-1 check of a guide change: guideId is present (null
// included). Whether the guide exists and fits the farm is checked under the
// lock.
func (r GuideChangeRequest) Validate(v *httpx.Validator) {
	v.Check(r.GuideID.Set, "guideId", httpx.IssueRequired, messages.InvalidData())
}

// wantGuide is the guide the request names: nil for null.
func (r GuideChangeRequest) wantGuide() *uuid.UUID {
	if !r.GuideID.Set || r.GuideID.Null {
		return nil
	}
	id := r.GuideID.V
	return &id
}

// GuideChangeResponse is the 200 of a guide change (§7.9): the cycle with its
// guide, the Toast and asOf.
type GuideChangeResponse struct {
	Cycle GuideCycle      `json:"cycle"`
	Toast string          `json:"toast"`
	AsOf  timex.LocalTime `json:"asOf"`
}

// GuideCycle is the cycle of a guide change: its id and guide (null = "fără
// ghid").
type GuideCycle struct {
	ID    uuid.UUID `json:"id"`
	Guide *GuideRef `json:"guide"`
}

// guideRoutes registers PATCH /api/cycles/{id}/guide on mux behind authed.
// The role check runs before the body is read: a vet or viewer gets 403
// FORBIDDEN.
func (h *Handler) guideRoutes(mux httpx.Router, authed httpx.Chain) {
	writes := authed.Append(auth.RequireRole(auth.Manager, auth.Owner))
	mux.Handle("PATCH /api/cycles/{id}/guide", writes.ThenFunc(h.changeGuide))
}

// changeGuide is PATCH /api/cycles/{id}/guide: the path id (malformed → 400
// bad_type on `id`) → decode → Validate → service.
func (h *Handler) changeGuide(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, httpx.Validation(httpx.Issue{Path: "id", Code: httpx.IssueBadType, Message: messages.InvalidData()}))
		return
	}
	req, err := httpx.Decode[GuideChangeRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := httpx.Validate(req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.ChangeGuide(r.Context(), p, id, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// ChangeGuide sets the guide of cycleID for p (§7.9, D10). req must have
// passed Validate. The cycle is read once to find its farm; a cycle of a farm
// p can't see → 403 FARM_FORBIDDEN; an unknown cycle → 404. Under the farm
// lock the cycle is read again and the rules of the file's header apply.
func (s *Service) ChangeGuide(ctx context.Context, p auth.Principal, cycleID uuid.UUID, req GuideChangeRequest) (GuideChangeResponse, error) {
	var res GuideChangeResponse
	err := s.store.InTx(ctx, func(tx db.Tx) error {
		c, err := cycleForGuide(ctx, tx.Q, cycleID)
		if err != nil {
			return err
		}
		if !p.CanSeeFarm(c.FarmID) {
			return httpx.FarmForbidden()
		}
		if err := ledger.LockFarms(ctx, tx.Q, c.FarmID); err != nil {
			return fmt.Errorf("farms: guide lock farm: %w", err)
		}
		if c, err = cycleForGuide(ctx, tx.Q, cycleID); err != nil { // read again under the lock
			return err
		}
		now := s.clock.Now() // read once the farm lock is held, as the change runner does
		res, err = s.applyGuide(ctx, tx, p, c, req.wantGuide(), now, timex.DayOf(now))
		return err
	})
	if err != nil {
		return GuideChangeResponse{}, err
	}
	return res, nil
}

// cycleForGuide reads the cycle of a guide change; no row → 404.
func cycleForGuide(ctx context.Context, q *dbq.Queries, cycleID uuid.UUID) (dbq.CycleGuideGetRow, error) {
	c, err := q.CycleGuideGet(ctx, cycleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, httpx.NotFound()
	}
	if err != nil {
		return c, fmt.Errorf("farms: guide cycle: %w", err)
	}
	return c, nil
}

// applyGuide runs the rules of a guide change on the locked cycle c and
// writes it. want is the requested guide (nil: none).
func (s *Service) applyGuide(ctx context.Context, tx db.Tx, p auth.Principal, c dbq.CycleGuideGetRow,
	want *uuid.UUID, now time.Time, today timex.Day) (GuideChangeResponse, error) {
	switch {
	case c.SeriesStatus == dbq.SeriesStatusClosed:
		return GuideChangeResponse{}, httpx.SeriesClosed(c.SeriesName)
	case c.EndDate != nil:
		return GuideChangeResponse{}, httpx.RefusedWith([]httpx.Refusal{{Field: "guideId", Message: messages.GuideOnlyOpenCycle()}}, nil)
	}
	var guide *GuideRef
	if want != nil {
		g, err := tx.Q.CycleGuideGuide(ctx, *want)
		if errors.Is(err, pgx.ErrNoRows) {
			return GuideChangeResponse{}, httpx.Validation(httpx.Issue{Path: "guideId", Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
		}
		if err != nil {
			return GuideChangeResponse{}, fmt.Errorf("farms: guide lookup: %w", err)
		}
		if c.GuideID != nil && *c.GuideID == g.ID {
			return s.guideResponse(c, &GuideRef{ID: g.ID, Name: g.Name}, now), nil // the same guide: no write, no audit, no event
		}
		if g.Type != c.FarmType {
			return GuideChangeResponse{}, httpx.RefusedWith([]httpx.Refusal{{
				Field: "guideId", Message: messages.GuideWrongType(g.Name, g.Type, c.FarmName, c.FarmType),
			}}, nil)
		}
		guide = &GuideRef{ID: g.ID, Name: g.Name}
	} else if c.GuideID == nil {
		return s.guideResponse(c, nil, now), nil // no guide to none: no write, no audit, no event
	}
	var guideID *uuid.UUID
	if guide != nil {
		guideID = &guide.ID
	}
	n, err := tx.Q.CycleGuideSet(ctx, dbq.CycleGuideSetParams{GuideID: guideID, ID: c.ID})
	if err != nil {
		return GuideChangeResponse{}, fmt.Errorf("farms: guide set: %w", err)
	}
	if n != 1 {
		return GuideChangeResponse{}, fmt.Errorf("farms: guide set updated %d cycles", n)
	}
	oldName, newName := c.GuideName, guideName(guide)
	summary := messages.GuideChanged(c.FarmName, c.SeriesName, newName)
	if err := audit.Write(ctx, tx.Q, audit.Row{
		At: now, UserID: &p.UserID, Action: dbq.AuditActionCycleGuideChange, Entity: entityCycle, EntityID: c.ID,
		RecordTypes: []string{recordTypeCycle}, FarmIDs: []uuid.UUID{c.FarmID}, RecordDate: &c.StartDate, Summary: &summary,
		Changes: []audit.Change{{
			Key: messages.AuditKeyGuide(), Field: "guide", Old: audit.OptText(oldName), New: audit.OptText(newName),
		}},
	}); err != nil {
		return GuideChangeResponse{}, err
	}
	sapt := calc.SAPT(calc.SeriesAge{PlacementDate: c.PlacementDate, AgeAtPlacementDays: int(c.AgeAtPlacementDays)}, today)
	if err := live.Emit(ctx, tx.Q, live.CycleEvent(live.TypeCycleGuideChanged, live.CyclePayload{
		CycleID: c.ID, FarmID: c.FarmID, SeriesID: c.SeriesID, Date: c.StartDate, Sapt: sapt,
	})); err != nil {
		return GuideChangeResponse{}, err
	}
	return s.guideResponse(c, guide, now), nil
}

// guideResponse is the answer with the cycle's guide set to guide.
func (s *Service) guideResponse(c dbq.CycleGuideGetRow, guide *GuideRef, now time.Time) GuideChangeResponse {
	return GuideChangeResponse{
		Cycle: GuideCycle{ID: c.ID, Guide: guide},
		Toast: messages.GuideChanged(c.FarmName, c.SeriesName, guideName(guide)),
		AsOf:  timex.At(now),
	}
}

// guideName is the name of a guide, nil for "fără ghid".
func guideName(g *GuideRef) *string {
	if g == nil {
		return nil
	}
	return &g.Name
}
