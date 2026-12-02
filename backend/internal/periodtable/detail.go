package periodtable

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Detail groups (plan M6-D7, Q6): with detail=halls or detail=sections the
// farm view adds, after "Total fermă", one group set per hall (an egg unit:
// a hall, or a section without parent and children) or per leaf section, in
// tree order, for the halls and sections that held birds in the shown cycle
// up to the period's end.

// `detail` values (§7.4).
const (
	detailFarm     = "farm"
	detailHalls    = "halls"
	detailSections = "sections"
)

// detailScope is the scope of one detail group set.
type detailScope struct {
	scope LeafScope
	hall  string // a compartment's hall code
	order int    // the farm's tree order
}

// detailScopes are the halls (detail=halls) or the leaf sections
// (detail=sections) of d, in tree order, from its seed rows (one per leaf of
// the farm, retired ones included).
func detailScopes(d LeafDays, detail string) []detailScope {
	unitCode, unitOrder := map[uuid.UUID]string{}, map[uuid.UUID]int{}
	for _, u := range d.Units {
		if _, ok := unitCode[u.UnitID]; !ok {
			unitCode[u.UnitID], unitOrder[u.UnitID] = u.Code, u.TreeOrder
		}
	}
	var out []detailScope
	seen := map[uuid.UUID]bool{}
	for _, r := range d.Seeds {
		switch detail {
		case detailHalls:
			if seen[r.UnitID] {
				continue
			}
			seen[r.UnitID] = true
			s, ok := d.UnitScope(r.UnitID)
			if !ok {
				continue
			}
			out = append(out, detailScope{scope: s, order: unitOrder[r.UnitID]})
		case detailSections:
			if seen[r.SectionID] {
				continue
			}
			seen[r.SectionID] = true
			ds := detailScope{scope: LeafScope{Kind: KindSection, ID: r.SectionID, Code: r.Code}, order: r.TreeOrder}
			if r.SectionID != r.UnitID {
				ds.scope.Kind, ds.hall = KindCompartment, unitCode[r.UnitID]
			}
			out = append(out, ds)
		}
	}
	slices.SortFunc(out, func(a, b detailScope) int { return a.order - b.order })
	return out
}

// enteredBefore reports whether birds entered a scope (or left it) before
// the first of its days: the cycle cumulants the leaf query seeds.
func enteredBefore(days []ScopeDay) bool {
	if len(days) == 0 {
		return false
	}
	d := days[0]
	base := d.Base.F + d.Base.M - d.Placed.F - d.Placed.M - d.TransferIn.F - d.TransferIn.M
	deaths := d.CumDeaths.F + d.CumDeaths.M - d.Mortality.F - d.Mortality.M - d.Culls.F - d.Culls.M
	return base > 0 || deaths > 0
}

// heldBirds reports whether a scope held birds in the shown cycle up to the
// last of its days (D7), or has a record among them (a past cycle without a
// flock count has records and no birds).
func heldBirds(days []ScopeDay, ownEggs bool) bool {
	if enteredBefore(days) {
		return true
	}
	for _, d := range days {
		if d.AliveStart.F+d.AliveStart.M+d.AliveEnd.F+d.AliveEnd.M > 0 ||
			d.Placed.F+d.Placed.M+d.TransferIn.F+d.TransferIn.M > 0 ||
			d.MortalityRows+d.FeedRows+d.Weighings.F+d.Weighings.M > 0 ||
			d.LegacyRows.F+d.LegacyRows.M+d.EmptyingRows.F+d.EmptyingRows.M > 0 ||
			(ownEggs && d.EggRows > 0) {
			return true
		}
	}
	return false
}

// emptiedBefore reports whether a scope may have emptied before its first
// day: no birds at its start, though birds entered it earlier in the cycle.
// Its empty_since then comes from calc.EmptySince (Rollup can't see it).
func emptiedBefore(days []ScopeDay) bool {
	return len(days) > 0 && days[0].AliveStart.F+days[0].AliveStart.M == 0 && enteredBefore(days)
}

// readEmptiedBefore returns the empty_since of the farm's sections at the end
// of day (the day before the loaded days), by section id: one statement.
func readEmptiedBefore(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, day timex.Day) (map[uuid.UUID]*timex.Day, error) {
	rows, err := calc.EmptySince(ctx, db, farmID, day)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]*timex.Day, len(rows))
	for _, r := range rows {
		if r.AliveEnd == 0 {
			out[r.SectionID] = r.EmptySince
		}
	}
	return out, nil
}
