package calc

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Scope is a set of bird-holding sections of one farm, for the scope
// readers (plan M6-D10): the whole farm when SectionID is nil, else that
// section's: a hall's compartments, or the section itself (a compartment, or
// a section without parent). Retired sections count. On the farm scope the
// readers give what FarmBase, FarmRemovals and ReadLatestWeighings give.
type Scope struct {
	FarmID    uuid.UUID
	SectionID *uuid.UUID
}

// ScopeBase is the base of §5.5 at scope s in [cycleStart, day]: the birds
// that entered it from outside it (placements and transfers in from a
// section outside the scope). A transfer row without a peer section is
// outside every hall and section, and outside the farm only when its
// transfer entry came from another farm (CalcFarmBase's rule).
func ScopeBase(ctx context.Context, db dbq.DBTX, s Scope, cycleStart, day timex.Day) (PerSex[int], error) {
	if cycleStart.After(day) {
		return PerSex[int]{}, errRange
	}
	r, err := dbq.New(db).SectionsScopeBase(ctx, dbq.SectionsScopeBaseParams{
		FarmID: s.FarmID, SectionID: s.SectionID, FromDay: cycleStart, ToDay: day,
	})
	if err != nil {
		return PerSex[int]{}, fmt.Errorf("calc: scope base %s–%s: %w", cycleStart, day, err)
	}
	return pair(r.BaseF, r.BaseM), nil
}

// ScopeRemovals is FarmRemovals at scope s: its deaths (mortality + culls,
// §5.5, D165) and sales (§5.4) in [from, to].
func ScopeRemovals(ctx context.Context, db dbq.DBTX, s Scope, from, to timex.Day) (Removals, error) {
	if from.After(to) {
		return Removals{}, errRange
	}
	r, err := dbq.New(db).SectionsScopeRemovals(ctx, dbq.SectionsScopeRemovalsParams{
		FarmID: s.FarmID, SectionID: s.SectionID, FromDay: from, ToDay: to,
	})
	if err != nil {
		return Removals{}, fmt.Errorf("calc: scope removals %s–%s: %w", from, to, err)
	}
	return Removals{Deaths: pair(r.DeathsF+r.CullsF, r.DeathsM+r.CullsM), Sold: pair(r.SoldF, r.SoldM)}, nil
}

// ReadScopeLatestWeighings is ReadLatestWeighings at scope s: Farm is the
// scope's latest weighing per sex (the first section in tree order when
// several weighed on that day), Sections each of its sections' latest.
func ReadScopeLatestWeighings(ctx context.Context, db dbq.DBTX, s Scope, from, to timex.Day) (LatestWeighings, error) {
	if from.After(to) {
		return LatestWeighings{}, errRange
	}
	rows, err := dbq.New(db).SectionsScopeLatestWeighings(ctx, dbq.SectionsScopeLatestWeighingsParams{
		FarmID: s.FarmID, SectionID: s.SectionID, FromDay: from, ToDay: to,
	})
	if err != nil {
		return LatestWeighings{}, fmt.Errorf("calc: scope latest weighings %s–%s: %w", from, to, err)
	}
	out := LatestWeighings{Sections: make(map[uuid.UUID]PerSex[*Weighing], len(rows))}
	for _, r := range rows {
		out.add(&Weighing{SectionID: r.SectionID, Code: r.Code, Date: r.Date, AvgWeightG: r.AvgWeightG, AliveEnd: int(r.AliveEnd)}, r.Sex)
	}
	return out, nil
}

// add records w, a row of a latest-weighings read (rows come per sex, newest
// first, then in tree order): the first row of a sex is the scope's.
func (l *LatestWeighings) add(w *Weighing, sex dbq.Sex) {
	s := l.Sections[w.SectionID]
	if sex == dbq.SexF {
		s.F = w
		if l.Farm.F == nil {
			l.Farm.F = w
		}
	} else {
		s.M = w
		if l.Farm.M == nil {
			l.Farm.M = w
		}
	}
	l.Sections[w.SectionID] = s
}
