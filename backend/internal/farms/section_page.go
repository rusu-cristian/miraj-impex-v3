package farms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// SectionInput is what the section builders take (ARC-6): the caller, the
// section, the asked cycle of its farm (nil = the default), the period
// (summary only) and the business day and instant.
type SectionInput struct {
	Principal auth.Principal
	SectionID uuid.UUID
	CycleID   *uuid.UUID
	Period    calc.Period
	Today     timex.Day
	Now       time.Time
}

// farmInput is the farm builders' Input for the section's farm.
func (in SectionInput) farmInput(farmID uuid.UUID) Input {
	return Input{Principal: in.Principal, FarmID: farmID, CycleID: in.CycleID, Period: in.Period, Today: in.Today, Now: in.Now}
}

// section is a section page's or summary's scope (plan M6-D10).
type section struct {
	id, farmID uuid.UUID
	code       string
	kind       string      // SectionKindHall | SectionKindCompartment | SectionKindSection
	hall       *SectionRef // a compartment's hall
	retired    bool
}

// loadSection reads the section id; ErrSectionNotFound when there is none.
func loadSection(ctx context.Context, db dbq.DBTX, id uuid.UUID) (section, error) {
	r, err := dbq.New(db).SectionsGet(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return section{}, ErrSectionNotFound
	}
	if err != nil {
		return section{}, fmt.Errorf("farms: section: %w", err)
	}
	s := section{id: r.ID, farmID: r.FarmID, code: r.Code, kind: SectionKindSection, retired: r.Retired}
	switch {
	case r.IsHall:
		s.kind = SectionKindHall
	case r.ParentID != nil && r.ParentCode != nil:
		s.kind = SectionKindCompartment
		s.hall = &SectionRef{ID: *r.ParentID, Code: *r.ParentCode}
	}
	return s, nil
}

// leafScope is the section as a periodtable scope (plan M6-D3).
func (s section) leafScope() periodtable.LeafScope {
	kind := periodtable.KindSection
	switch s.kind {
	case SectionKindHall:
		kind = periodtable.KindHall
	case SectionKindCompartment:
		kind = periodtable.KindCompartment
	}
	return periodtable.LeafScope{Kind: kind, ID: s.id, Code: s.code}
}

// calcScope is the section as a calc scope reader's scope.
func (s section) calcScope() calc.Scope {
	id := s.id
	return calc.Scope{FarmID: s.farmID, SectionID: &id}
}

// eggHall is the hall whose eggs a compartment shows (Q5, Q12): its code
// for a compartment, "" otherwise.
func (s section) eggHall() string {
	if s.hall == nil {
		return ""
	}
	return s.hall.Code
}

// BuildSectionPage builds GET /api/sections/{id}/page (§7.3, plan M6-D10,
// Q12, proposed) on db: the farm page's header for a hall (its compartments
// summed), a compartment or a section without parent. The cycles are the
// section's farm's; the shown one is chosen as on the farm page. It does
// not check the caller's access (the service does, on the section's farm);
// the principal only decides the actions. ErrSectionNotFound and
// ErrCycleNotFound name a missing section or a cycle of another farm.
func BuildSectionPage(ctx context.Context, db dbq.DBTX, in SectionInput) (SectionPageResponse, error) {
	sec, err := loadSection(ctx, db, in.SectionID)
	if err != nil {
		return SectionPageResponse{}, err
	}
	return buildSectionPage(ctx, db, sec, in)
}

func buildSectionPage(ctx context.Context, db dbq.DBTX, sec section, in SectionInput) (SectionPageResponse, error) {
	q := dbq.New(db)
	farm, err := q.FarmsGetFarm(ctx, sec.farmID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SectionPageResponse{}, ErrFarmNotFound
	}
	if err != nil {
		return SectionPageResponse{}, fmt.Errorf("farms: section page farm: %w", err)
	}
	cycles, err := calc.FarmCycles(ctx, db, sec.farmID)
	if err != nil {
		return SectionPageResponse{}, err
	}
	shown, err := pickCycle(cycles, in.CycleID)
	if err != nil {
		return SectionPageResponse{}, err
	}

	res := SectionPageResponse{
		Farm: PageFarm{ID: farm.ID, Name: farm.Name, Type: auth.FarmType(farm.Type), Guide: guideRef(farm.GuideID, farm.GuideName)},
		Section: SectionHeader{
			ID: sec.id, Code: sec.code, Kind: sec.kind, Hall: sec.hall, Compartments: []SectionRef{}, Retired: sec.retired,
		},
		Cycles: make([]CycleItem, 0, len(cycles)),
		Tabs:   []string{},
		AsOf:   timex.At(in.Now),
	}
	leaves := []uuid.UUID{sec.id}
	if sec.kind == SectionKindHall {
		rows, err := q.SectionsCompartments(ctx, sec.id)
		if err != nil {
			return SectionPageResponse{}, fmt.Errorf("farms: section page compartments: %w", err)
		}
		leaves = leaves[:0]
		for _, r := range rows {
			res.Section.Compartments = append(res.Section.Compartments, SectionRef{ID: r.ID, Code: r.Code})
			leaves = append(leaves, r.ID)
		}
	}
	for _, c := range cycles {
		from, to := saptSpan(c, in.Today)
		res.Cycles = append(res.Cycles, CycleItem{
			ID: c.ID, Series: c.SeriesName, Label: messages.CycleLabel(c.StartDate, c.EndDate, from, to),
			Open: c.EndDate == nil, StartInferred: c.StartInferred,
		})
	}

	// Today's count of the scope decides Vânzare; only a manager or owner can get it.
	canManage := in.Principal.Role.In(auth.Manager, auth.Owner)
	var aliveToday *calc.PerSex[int]
	if shown != nil {
		last := lastDay(shown.Cycle, in.Today)
		res.Cycle = pageCycle(*shown, last)
		res.Farm.Guide = nil // the cycle's snapshot wins, "fără ghid" included
		if shown.Guide != nil {
			res.Farm.Guide = &GuideRef{ID: shown.Guide.ID, Name: shown.Guide.Name}
		}
		res.Tabs = tabsFor(shown.Type(farm.Type))
		if shown.HasBirdEvents {
			alive, err := scopeAlive(ctx, db, sec.farmID, leaves, last)
			if err != nil {
				return SectionPageResponse{}, err
			}
			res.Alive = &httpx.SexPair[int]{F: alive.F, M: alive.M}
			if alive.F+alive.M == 0 {
				if res.EmptySince, err = scopeEmptySince(ctx, db, sec, shown.StartDate, last); err != nil {
					return SectionPageResponse{}, err
				}
			}
			if last == in.Today {
				aliveToday = &alive
			}
		}
	}
	if canManage && aliveToday == nil {
		alive, err := scopeAlive(ctx, db, sec.farmID, leaves, in.Today)
		if err != nil {
			return SectionPageResponse{}, err
		}
		aliveToday = &alive
	}
	birdsToday := aliveToday != nil && aliveToday.F+aliveToday.M > 0
	res.Actions = sectionActionsFor(in.Principal.Role, birdsToday)
	return res, nil
}

// scopeAlive is Σ the birds at the end of day over the leaves (§5.3).
func scopeAlive(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, leaves []uuid.UUID, day timex.Day) (calc.PerSex[int], error) {
	rows, err := calc.SectionsAliveEnd(ctx, db, farmID, day)
	if err != nil {
		return calc.PerSex[int]{}, err
	}
	var out calc.PerSex[int]
	for _, r := range rows {
		if slices.Contains(leaves, r.SectionID) {
			out.F += r.AliveEnd.F
			out.M += r.AliveEnd.M
		}
	}
	return out, nil
}

// scopeEmptySince is the section's empty_since at the end of day (§5.3),
// nil while it has birds, when it never had any or when it emptied before
// cycleStart (an earlier cycle's emptying is not this cycle's).
func scopeEmptySince(ctx context.Context, db dbq.DBTX, sec section, cycleStart, day timex.Day) (*timex.Day, error) {
	empties, err := calc.EmptySince(ctx, db, sec.farmID, day)
	if err != nil {
		return nil, err
	}
	for _, e := range empties {
		if e.SectionID == sec.id {
			return emptiedSince(e, cycleStart), nil
		}
	}
	return nil, nil
}

// emptiedSince is e's empty_since when e is empty and emptied on or after
// cycleStart; nil otherwise.
func emptiedSince(e calc.SectionEmpty, cycleStart timex.Day) *timex.Day {
	if e.AliveEnd != 0 || e.EmptySince == nil || e.EmptySince.Before(cycleStart) {
		return nil
	}
	since := *e.EmptySince
	return &since
}

// sectionActionsFor is the section page's actions (Q12): a manager or owner
// may move birds, and sell while the scope has birds today; newCycle and
// changeGuide are farm actions, never offered here. Anyone else gets none.
func sectionActionsFor(role auth.Role, birdsToday bool) Actions {
	if !role.In(auth.Manager, auth.Owner) {
		return Actions{}
	}
	return Actions{Move: true, Sell: birdsToday}
}

// SectionPage is the section page of sectionID for p (§7.3, Q12): the
// caller's access is checked on the section's farm (M2 D4). Errors are
// envelope errors: 403 FARM_FORBIDDEN for a section of a farm outside the
// caller's farms (an unknown id too, for anyone but the owner), 404
// NOT_FOUND for an owner's unknown section and for a cycle of another farm.
func (s *Service) SectionPage(ctx context.Context, p auth.Principal, sectionID uuid.UUID, cycleID *uuid.UUID) (SectionPageResponse, error) {
	now := s.clock.Now()
	in := SectionInput{Principal: p, SectionID: sectionID, CycleID: cycleID, Today: timex.DayOf(now), Now: now}
	var res SectionPageResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) error {
		sec, err := s.sectionFor(ctx, tx, p, sectionID)
		if err != nil {
			return err
		}
		res, err = buildSectionPage(ctx, tx, sec, in)
		return err
	})
	if err != nil {
		return SectionPageResponse{}, sectionError(p, err)
	}
	return res, nil
}

// sectionFor reads the section and checks p's access to its farm.
func (s *Service) sectionFor(ctx context.Context, db dbq.DBTX, p auth.Principal, id uuid.UUID) (section, error) {
	sec, err := loadSection(ctx, db, id)
	if err != nil {
		return section{}, err
	}
	if !p.CanSeeFarm(sec.farmID) {
		return section{}, httpx.FarmForbidden()
	}
	return sec, nil
}

// sectionError maps a section builder's error to the envelope (M2 D4): an
// unknown section is 404 for the owner and 403 FARM_FORBIDDEN for anyone
// else (an id outside the caller's farms tells nothing); a cycle of another
// farm is 404. Other errors pass through.
func sectionError(p auth.Principal, err error) error {
	switch {
	case errors.Is(err, ErrSectionNotFound) && p.Role != auth.Owner:
		return httpx.FarmForbidden()
	case errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrFarmNotFound), errors.Is(err, ErrCycleNotFound):
		return httpx.NotFound()
	}
	return err
}
