package periodtable

import (
	"context"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
)

// A past cycle without a flock count (Seria 2025 at Hîrbovăț, D52, D54): the
// register has eggs and deaths per compartment but no birds alive, so the
// Rezumat has no vii, no % ouat and no guide, and its deaths come from
// legacy_mortality.

// TableCycle is the cycle as the PeriodTable counts its weeks, which the
// summary and WeekSeries share so that they agree with the table. For a past
// cycle without a flock count (legacy true) its start moves to the first
// register day, so its weeks and "din N" count the register's weeks (M2 Q7:
// SAPT 23–65, 43 weeks, where the cycle itself starts in SAPT 19); without
// any register record it stays as it is (its period then has no records).
// Any other cycle is returned as it is, without a read.
func TableCycle(ctx context.Context, db dbq.DBTX, c calc.CycleInfo) (cycle calc.Cycle, legacy bool, err error) {
	cycle = c.Cycle
	if c.HasBirdEvents || c.EndDate == nil {
		return cycle, false, nil
	}
	start, err := registerStart(ctx, db, c.FarmID, c.StartDate, *c.EndDate)
	if err != nil {
		return calc.Cycle{}, false, err
	}
	if start != nil {
		cycle.StartDate = *start
	}
	return cycle, true, nil
}

// legacyDeathCells writes a register death count of a past cycle without a
// flock count (§5.5) under keyF and keyM: Rezumat's Morți (deaths.*) and
// Păsări's Mortalitate (mortality.*) are the same figure, Σ deaths of the
// rows that are not emptying (legacyCount).
func legacyDeathCells(w *cellWriter, a acc, keyF, keyM string) {
	for _, s := range []struct {
		key                   string
		deaths, rows, emptied int
	}{
		{keyF, a.legacyDeaths.F, a.legacyRows.F, a.emptyingRows.F},
		{keyM, a.legacyDeaths.M, a.legacyRows.M, a.emptyingRows.M},
	} {
		v, reason := legacyCount(s.deaths, s.rows, s.emptied)
		w.set(s.key, v)
		if reason != "" {
			w.reason(s.key, reason)
		}
	}
}

// legacyCount is one sex's register deaths of a past cycle without a flock
// count: the deaths of its rows that are not emptying; null with the reason
// "emptying" ("– golire, nu mortalitate") with only emptying rows, since
// removals when the halls were emptied are never mortality (D52, D54, D92);
// null without a register row.
func legacyCount(deaths, rows, emptying int) (*num.Num, string) {
	switch {
	case rows > 0:
		return numInt(deaths), ""
	case emptying > 0:
		return nil, ReasonEmptying
	}
	return nil, ""
}
