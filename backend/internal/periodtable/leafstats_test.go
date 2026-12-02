package periodtable

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// BuildLeafStats (the series page panels' tab Stats, Q15, ARC-4) on the
// hand-built farms: each Stat equals its tab's BuildCharts Stat, from the
// leaf query once and without the tabs' own reads.

func (f *farmT) leafStats(q TableQuery, ids ...string) ([]ChartStat, error) {
	if q.View == "" {
		q.View, q.FarmID = "farm", &f.farm
	}
	return BuildLeafStats(context.Background(), f.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true}, ids)
}

func statJSON(t *testing.T, st ChartStat) string {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestBuildLeafStatsMatchesCharts: on a laying farm (open cycle, today), a
// growth farm (closed cycle with weighings) and a past cycle without a flock
// count, every Stat equals the one of its tab's charts, in ids order.
func TestBuildLeafStatsMatchesCharts(t *testing.T) {
	for _, x := range []struct {
		name string
		farm func(*testing.T) *farmT
		ids  []string
	}{
		{"laying", newFarmT, []string{StatDeaths, StatConsumption, StatEggs, StatIncPct, StatEggWeight}},
		{"growth", newGrowthFarm, []string{StatConsumption, StatWeighings, StatDeaths}},
		{"no flock count", newLegacyFarm, []string{StatDeaths, StatConsumption, StatEggs, StatIncPct, StatEggWeight}},
	} {
		t.Run(x.name, func(t *testing.T) {
			f := x.farm(t)
			got, err := f.leafStats(TableQuery{}, x.ids...)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(x.ids) {
				t.Fatalf("got %d Stats, want %d", len(got), len(x.ids))
			}
			for i, id := range x.ids {
				charts := f.charts(TableQuery{Tab: leafStatTabs[id]})
				want, ok := leafStatByID(charts.Stats, id)
				if !ok {
					t.Fatalf("%s: not in the %s charts' Stats", id, leafStatTabs[id])
				}
				if g, w := statJSON(t, got[i]), statJSON(t, want); g != w {
					t.Errorf("%s = %s\nwant the charts' %s", id, g, w)
				}
			}
		})
	}
}

// TestBuildLeafStatsFigures pins a few of the hand-built figures, so that
// the equality above can't hold on two empty Stats.
func TestBuildLeafStatsFigures(t *testing.T) {
	f := newGrowthFarm(t)
	got, err := f.leafStats(TableQuery{}, StatWeighings, StatConsumption)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := got[0].(WeighingsStat)
	if w.Days != 1 || w.Latest == nil || w.Latest.F == nil || w.Latest.F.Decimal().StringFixed(2) != "499.59" {
		t.Errorf("weighings = %s, want one day, ♀ 499,59 g", statJSON(t, got[0]))
	}
	c, _ := got[1].(ConsumptionStat)
	if c.Kg.F == nil || c.Kg.M == nil || c.Days == 0 {
		t.Errorf("consumption = %s, want kg per sex and feed days", statJSON(t, got[1]))
	}

	l := newLegacyFarm(t)
	got, err = l.leafStats(TableQuery{}, StatDeaths, StatConsumption, StatEggs)
	if err != nil {
		t.Fatal(err)
	}
	if g, want := statJSON(t, got[0]), `{"id":"deaths","F":104,"M":1}`; g != want {
		t.Errorf("legacy deaths = %s, want %s (without the emptying)", g, want)
	}
	if c, _ := got[1].(ConsumptionStat); c.Kg.F != nil || c.Kg.M != nil || c.Days != 0 {
		t.Errorf("legacy consumption = %s, want no kg (no feed row)", statJSON(t, got[1]))
	}
	if e, _ := got[2].(EggsStat); e.Total != 263+100+50 || e.Days != 3 {
		t.Errorf("legacy eggs = %s, want 413 over 3 days", statJSON(t, got[2]))
	}
}

// TestBuildLeafStatsStatements (ARC-4): the cycle read, one leaf query and
// the guide reads, whatever the number of tabs; no Hrană feed or stock read
// although the cycle is open and the period ends today; no read without ids.
func TestBuildLeafStatsStatements(t *testing.T) {
	f := newFarmT(t)
	pool, st := tracedPool(t, f.d)
	run := func(t *testing.T, q TableQuery, ids []string, want ...string) {
		t.Helper()
		q.View, q.FarmID = "farm", &f.farm
		if _, err := BuildLeafStats(context.Background(), pool, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Prices: true}, ids); err != nil {
			t.Fatal(err)
		}
		if got := st.take(); !slices.Equal(got, want) {
			t.Errorf("statements %q, want %q", got, want)
		}
	}
	t.Run("three tabs", func(t *testing.T) {
		run(t, TableQuery{CycleID: &f.cycle}, []string{StatDeaths, StatConsumption, StatEggs, StatIncPct, StatEggWeight},
			"CalcCycleByID", "PeriodTableDays", "CalcGuideWeeks", "CalcSettings")
	})
	t.Run("no ids", func(t *testing.T) {
		run(t, TableQuery{}, nil)
	})
	t.Run("empty period", func(t *testing.T) {
		run(t, TableQuery{Period: Period{Kind: "interval", From: testdb.Today.AddDays(-400), To: testdb.Today.AddDays(-390)}},
			[]string{StatEggs}, "CalcFarmCycles")
	})
}

// TestBuildLeafStatsErrors: a Stat that needs its tab's own reads is
// ErrUnsupported; a Producție Stat on a growth cycle is ErrTabNotForCycle,
// first or after another tab; an empty period gives no Stat.
func TestBuildLeafStatsErrors(t *testing.T) {
	f := newGrowthFarm(t)
	for _, x := range []struct {
		name string
		ids  []string
		want error
	}{
		{"culls", []string{StatDeaths, StatCulls}, ErrUnsupported},
		{"deliveries", []string{StatDeliveries}, ErrUnsupported},
		{"eggs on growth", []string{StatEggs}, ErrTabNotForCycle},
		{"eggs after weighings on growth", []string{StatWeighings, StatEggWeight}, ErrTabNotForCycle},
	} {
		t.Run(x.name, func(t *testing.T) {
			if _, err := f.leafStats(TableQuery{}, x.ids...); !errors.Is(err, x.want) {
				t.Errorf("err = %v, want %v", err, x.want)
			}
		})
	}
	got, err := f.leafStats(TableQuery{Period: Period{Kind: "interval", From: testdb.Today.AddDays(-400), To: testdb.Today.AddDays(-390)}}, StatWeighings)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty period: %v, %v; want [] and no error", got, err)
	}
}
