package periodtable

import (
	"context"
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Producție charts and Stats (plan M6 T8 criteria 3–4) on the hand-built
// farm T (build_test.go): H1 (H1.1, H1.2, ♀ 200) lays 156 eggs a day from
// 09.10 (Cat. 1 · 2 · 3 = 1 · 2 · 3, incubabile 150, jos 4, 60 g), H2 (♀
// 50) 32 eggs a day 09.10–17.11 (0 · 1 · 1, 30, 2, 62 g); the guide's lay
// is 50 … 87 % in SAPT 21–27, without an egg weight.

func (f *farmT) productieCharts(q TableQuery) ChartsResponse {
	f.t.Helper()
	q.Tab = tabProductie
	return f.charts(q)
}

// TestProductieChartsMatchTable: every chart point is the Producție table's
// week cell (the same rollup), and the Stats are its totals over the whole
// cycle.
func TestProductieChartsMatchTable(t *testing.T) {
	f := newFarmT(t)
	resp := f.productieCharts(TableQuery{})
	diff(t, "charts", []string{ChartLay, ChartEggWeight, ChartIncPct}, chartIDs(resp))
	diff(t, "stats", []string{StatEggs, StatLay, StatPeak, StatEggWeight, StatIncPct, StatCatPct}, statIDs(resp))
	table := f.build(TableQuery{Tab: tabProductie, Count: 7})
	if len(table.Weeks) != 7 {
		t.Fatalf("%d table weeks", len(table.Weeks))
	}

	lay, ew, inc := chartOf(t, resp, ChartLay), chartOf(t, resp, ChartEggWeight), chartOf(t, resp, ChartIncPct)
	if lay.Band == nil || lay.Band.Kind != BandPts || lay.Band.Value.String() != "3" || lay.Axis != AxisSapt || lay.Unit != UnitPct ||
		lay.NoGuide || lay.PartialGuide || len(lay.Series) != 1 || lay.Series[0].ID != SeriesF {
		t.Errorf("lay chart: band %+v axis %s unit %s noGuide %v partial %v series %d", lay.Band, lay.Axis, lay.Unit, lay.NoGuide, lay.PartialGuide, len(lay.Series))
	}
	if ew.Band != nil || ew.Unit != UnitG || !ew.PartialGuide || ew.NoGuide || inc.Band != nil || inc.PartialGuide || inc.Unit != UnitPct {
		t.Errorf("eggWeight band %v partial %v; incPct band %v partial %v", ew.Band, ew.PartialGuide, inc.Band, inc.PartialGuide)
	}
	for _, w := range table.Weeks {
		k := w.Sapt
		pl, pe, pi := at(t, seriesOf(t, lay, SeriesF), k), at(t, seriesOf(t, ew, SeriesF), k), at(t, seriesOf(t, inc, SeriesF), k)
		want := []string{cell(w.Cells, KeyLayPct), cell(w.Cells, KeyLayGuide), cell(w.Cells, KeyEggWeight), "null", cell(w.Cells, KeyIncPct), "absent"}
		got := []string{rn(pl.Value, 4), guideText(pl, 4), rn(pe.Value, 4), guideText(pe, 4), rn(pi.Value, 4), guideText(pi, 4)}
		diff(t, "SAPT "+itoa(k), want, got)
		if r := rowAt(t, ew, k); r.Reasons["F.guide"] != ReasonNoGuide {
			t.Errorf("eggWeight SAPT %d reasons %v", k, r.Reasons)
		}
	}

	tc := table.Totals.Cells
	eggs := statOf[EggsStat](t, resp, StatEggs)
	ls := statOf[LayStat](t, resp, StatLay)
	inS := statOf[IncPctStat](t, resp, StatIncPct)
	cat := statOf[CatPctStat](t, resp, StatCatPct)
	// 156 × 41 days + 32 × 40 days; incubabile 150 × 41 + 30 × 40.
	diff(t, "eggs", []string{"7676 41", "7350"}, []string{itoa(eggs.Total) + " " + itoa(eggs.Days), itoa(inS.Eggs)})
	diff(t, "totals", []string{cell(tc, KeyEggs), cell(tc, KeyLayPct), cell(tc, KeyLayGuide), cell(tc, KeyLayDiff), table.Totals.Status[KeyLayPct],
		cell(tc, KeyIncPct), cell(tc, KeyCat1Pct), cell(tc, KeyCat2Pct), cell(tc, KeyCat3Pct)},
		[]string{itoa(eggs.Total), rn(ls.Pct, 4), rn(ls.Guide, 4), rn(ls.DiffPts, 4), string(*ls.Status),
			rn(inS.Pct, 4), rn(cat.Cat1, 4), rn(cat.Cat2, 4), rn(cat.Cat3, 4)})

	// The peak is the week with the highest lay %; the egg weight the latest week's.
	pk := statOf[PeakStat](t, resp, StatPeak)
	var bestV decimal.Decimal
	bestK := 0
	for i := len(table.Weeks) - 1; i >= 0; i-- { // oldest first: a tie keeps the earlier week
		w := table.Weeks[i]
		if v := w.Cells[KeyLayPct]; v != nil && (bestK == 0 || v.Decimal().GreaterThan(bestV)) {
			bestV, bestK = v.Decimal(), w.Sapt
		}
	}
	if pk.Sapt == nil || *pk.Sapt != bestK || !pk.Pct.Decimal().Equal(bestV) {
		t.Errorf("peak %v %v, want SAPT %d %s", pk.Sapt, pk.Pct, bestK, bestV)
	}
	es := statOf[EggWeightStat](t, resp, StatEggWeight)
	if es.Sapt == nil || *es.Sapt != 27 || rn(es.G, 4) != cell(weekOf(t, table, 27).Cells, KeyEggWeight) {
		t.Errorf("eggWeight stat %v %v", es.Sapt, es.G)
	}
}

// TestProductieChartsNoEggs: a period without an egg entry has null points
// and null Stats (no peak, no egg weight), lists never null.
func TestProductieChartsNoEggs(t *testing.T) {
	f := newFarmT(t)
	f.exec(`update egg_production set deleted_at = now() where farm_id = $1`, f.farm)
	resp := f.productieCharts(TableQuery{})
	for _, id := range []string{ChartLay, ChartEggWeight, ChartIncPct} {
		for _, p := range seriesOf(t, chartOf(t, resp, id), SeriesF) {
			if p.Value != nil {
				t.Errorf("%s SAPT %d = %s", id, p.Sapt, rn(p.Value, 2))
			}
		}
	}
	eggs := statOf[EggsStat](t, resp, StatEggs)
	pk := statOf[PeakStat](t, resp, StatPeak)
	es := statOf[EggWeightStat](t, resp, StatEggWeight)
	inc := statOf[IncPctStat](t, resp, StatIncPct)
	cat := statOf[CatPctStat](t, resp, StatCatPct)
	ls := statOf[LayStat](t, resp, StatLay)
	if eggs.Total != 0 || eggs.Days != 0 || pk.Sapt != nil || pk.Pct != nil || es.G != nil || inc.Pct != nil || cat.Cat1 != nil || ls.Pct != nil {
		t.Errorf("no eggs: %+v %+v %+v %+v %+v %+v", eggs, pk, es, inc, cat, ls)
	}
	// The guide is still there: the lay guide line stays, nothing is compared.
	if ls.Guide == nil || ls.Status != nil {
		t.Errorf("lay stat without eggs: %+v", ls)
	}
}

// TestProductieChartsViews: the series view compares with no guide (Q7);
// a growth cycle has no Producție (the table's refusal).
func TestProductieChartsViews(t *testing.T) {
	f := newFarmT(t)
	resp := f.productieCharts(TableQuery{View: "series", SeriesID: &f.series})
	lay := chartOf(t, resp, ChartLay)
	ls := statOf[LayStat](t, resp, StatLay)
	if lay.Band != nil || lay.PartialGuide || at(t, seriesOf(t, lay, SeriesF), 22).Guide != nil || ls.Guide != nil || ls.Status != nil || ls.Pct == nil ||
		chartOf(t, resp, ChartEggWeight).PartialGuide {
		t.Errorf("series: lay band %v partial %v, stat %+v", lay.Band, lay.PartialGuide, ls)
	}
	if r := rowAt(t, lay, 22); r.Farm != "Ferma T" {
		t.Errorf("series farm column %q", r.Farm)
	}

	f.exec(`update cycle set guide_id = null where id = $1`, f.cycle)
	f.exec(`update farm set guide_id = null, type = 'growth' where id = $1`, f.farm)
	_, err := BuildCharts(context.Background(), f.d.App, Input{Query: TableQuery{View: "farm", FarmID: &f.farm, Tab: tabProductie},
		Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms})
	if !errors.Is(err, ErrTabNotForCycle) {
		t.Errorf("productie on a growth cycle: %v", err)
	}
}
