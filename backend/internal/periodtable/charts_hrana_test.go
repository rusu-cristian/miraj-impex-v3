package periodtable

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Hrană charts and Stats (plan M6 T8 criteria 1–2) on newHranaFarm
// (tab_hrana_test.go): H5 (H5.1, H5.2) and H7 (H7.1, H7.2), ♀ 100 · ♂ 10
// each from 08.10, ♀ 100 g · ♂ 120 g against the guide's 110 · 125 g, H7
// sold out on 14.11; deliveries Breeder F 12.11 900 kg unpriced, 13.11
// 1 000 kg for 5 000 lei, Cocoși F (♂) 13.11 200 kg and 16.11 100 kg
// unpriced.

func (f *hranaFarm) hranaCharts(q TableQuery, prices bool) ChartsResponse {
	f.t.Helper()
	if q.View == "" {
		q.View, q.FarmID = "farm", &f.farm
	}
	q.Tab = tabHrana
	resp, err := BuildCharts(context.Background(), f.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: prices})
	if err != nil {
		f.t.Fatalf("BuildCharts(%+v): %v", q, err)
	}
	return resp
}

func chartIDs(resp ChartsResponse) []string {
	out := []string{}
	for _, c := range resp.Charts {
		out = append(out, c.ID)
	}
	return out
}

func statIDs(resp ChartsResponse) []string {
	out := []string{}
	for _, st := range resp.Stats {
		out = append(out, statID(st))
	}
	return out
}

// pointOn is the point of day d (axis date).
func pointOn(t *testing.T, pts []Point, d timex.Day) Point {
	t.Helper()
	for _, p := range pts {
		if p.Date != nil && *p.Date == d {
			return p
		}
	}
	t.Fatalf("no point on %s", d)
	return Point{}
}

func TestHranaChartsFarm(t *testing.T) {
	f := newHranaFarm(t)
	resp := f.hranaCharts(TableQuery{}, true)
	diff(t, "charts", []string{ChartFeedG, ChartFeedKg, ChartStock}, chartIDs(resp))
	diff(t, "stats", []string{StatConsumption, StatDeliveries, StatFeedToday, StatFeedDaysLeft}, statIDs(resp))

	// feedG: the week rows' g (kg ÷ fed bird-days) against the guide.
	g := chartOf(t, resp, ChartFeedG)
	if g.Axis != AxisSapt || g.Unit != UnitG || g.Band == nil || g.Band.Kind != BandPct || g.Band.Value.String() != "10" ||
		g.NoGuide || g.PartialGuide || g.Status != nil || len(g.Table) != 7 {
		t.Errorf("feedG: axis %s unit %s band %+v noGuide %v partial %v status %v rows %d", g.Axis, g.Unit, g.Band, g.NoGuide, g.PartialGuide, g.Status, len(g.Table))
	}
	var got []string
	for _, k := range []int{22, 23} {
		pf, pm := at(t, seriesOf(t, g, SeriesF), k), at(t, seriesOf(t, g, SeriesM), k)
		got = append(got, itoa(k)+" "+rn(pf.Value, 2)+" "+guideText(pf, 2)+" "+rn(pm.Value, 2)+" "+guideText(pm, 2))
	}
	diff(t, "feedG", []string{"22 100 110 120 125", "23 100 110 120 125"}, got)
	diff(t, "feedG table SAPT 22", []string{"F=100", "F.guide=110", "M=120", "M.guide=125"}, cellsOf(rowAt(t, g, 22).Cells, "F", "F.guide", "M", "M.guide"))

	// feedKg: one point per day, no guide line; 15.10 is ♀ 400 × 100 g, ♂ 40 × 120 g.
	kg := chartOf(t, resp, ChartFeedKg)
	kgF, kgM := seriesOf(t, kg, SeriesF), seriesOf(t, kg, SeriesM)
	p := pointOn(t, kgF, day(time.October, 15))
	if len(kgF) != 42 || len(kg.Table) != 42 || rn(p.Value, 1) != "40" || rn(pointOn(t, kgM, day(time.October, 15)).Value, 1) != "4.8" ||
		p.Guide != nil || kg.Band != nil || kg.Axis != AxisDate || kg.Unit != UnitKg {
		t.Errorf("feedKg: %d points, 15.10 %s guide %v band %v", len(kgF), rn(p.Value, 1), p.Guide, kg.Band)
	}
	// The lamp compares kg, not g: the D163 rows of 03–04.11 hold 6 kg where
	// g × birds is 10, which takes ♀ just past −10 % (g says −9,1 %).
	if kg.Status == nil || *kg.Status != calc.Abatere {
		t.Errorf("feedKg status = %v", kg.Status)
	}

	// stock: one series per feed type with a movement, by name, as calc.StockAt.
	st := chartOf(t, resp, ChartStock)
	var heads []string
	for _, s := range st.Series {
		heads = append(heads, s.ID+" "+s.Label+" "+string(s.Sex))
	}
	diff(t, "stock series", []string{f.breeder.String() + " Breeder F ", f.cocosi.String() + " Cocoși F M"}, heads)
	stockAt, err := calc.StockAt(context.Background(), f.d.App, f.farm, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range st.Series {
		last := s.Points[len(s.Points)-1]
		if len(s.Points) != 42 || last.Date.String() != "2026-11-18" || !last.Value.Decimal().Equal(stockAt[i].Kg) {
			t.Errorf("stock %s: %d points, last %s %s, want %s", s.Label, len(s.Points), last.Date, rn(last.Value, 1), stockAt[i].Kg)
		}
	}
	if v := pointOn(t, st.Series[1].Points, day(time.November, 15)); rn(v.Value, 0) != "200" {
		t.Errorf("Cocoși F stock 15.11 = %s, want 200", rn(v.Value, 0))
	}
	if c := st.Table[len(st.Table)-1].Cells; !c[f.cocosi.String()].Decimal().Equal(decimal.NewFromInt(300)) {
		t.Errorf("stock table 18.11 = %v", c)
	}

	// Stats.
	cs := statOf[ConsumptionStat](t, resp, StatConsumption)
	got = []string{
		"g " + rn(cs.G.F, 4) + " " + rn(cs.G.M, 4), "guide " + rn(cs.Guide.F, 4) + " " + rn(cs.Guide.M, 4),
		"diff " + rn(cs.DiffPct.F, 2) + " " + rn(cs.DiffPct.M, 2), "status " + string(*cs.Status), "days " + itoa(cs.Days),
	}
	// 41 fed days (09.10–18.11; 08.10 is the placement day: no bird at the
	// start), each day's register g 100 · 120 (the D163 rows included).
	diff(t, "consumption", []string{"g 4100 4920", "guide 4510 5125", "diff -9.09 -4", "status in_norma", "days 41"}, got)
	var sumF decimal.Decimal
	for _, p := range kgF {
		if p.Value != nil {
			sumF = sumF.Add(p.Value.Decimal())
		}
	}
	if !cs.Kg.F.Decimal().Equal(sumF) {
		t.Errorf("consumption kg ♀ %s, Σ feedKg %s", cs.Kg.F, sumF)
	}

	dl := statOf[DeliveriesStat](t, resp, StatDeliveries)
	got = []string{"kg " + dl.Kg.String() + " lei " + rn(dl.Lei, 0) + " " + dl.Note}
	for _, d := range dl.ByType {
		got = append(got, d.FeedTypeID.String()+" "+d.Type+" "+string(d.Sex)+" "+d.Kg.String())
	}
	diff(t, "deliveries", []string{"kg 2200 lei 5000 Lei fără cele 3 livrări fără preț (1\u202f200 kg).",
		f.breeder.String() + " Breeder F  1900", f.cocosi.String() + " Cocoși F M 300"}, got)

	// feedToday: H7 is empty; H5 is fed 100 · 120 g.
	ft := statOf[FeedTodayStat](t, resp, StatFeedToday)
	got = []string{rn(ft.F, 2), rn(ft.M, 2), rn(ft.GuideF, 0), rn(ft.GuideM, 0), string(*ft.Status), ft.Reason, ft.Note}
	diff(t, "feedToday", []string{"100", "120", "110", "125", "in_norma", "", "H7 goală din 14.11"}, got)
	fd := statOf[FeedDaysLeftStat](t, resp, StatFeedDaysLeft)
	got = nil
	for _, it := range fd.Items {
		got = append(got, it.Type+" "+it.Kg.String())
	}
	diff(t, "feedDaysLeft", []string{"Breeder F " + stockAt[0].Kg.String(), "Cocoși F 300"}, got)
	if *fd.Items[1].ForSex != "M" || fd.Items[0].ForSex != nil {
		t.Errorf("feedDaysLeft forSex %v %v", fd.Items[0].ForSex, *fd.Items[1].ForSex)
	}
}

// TestHranaChartsStatus: the kg/zi caption lamp turns abatere when Σ kg is
// more than tolerance.feed_pct off Σ guide g × birds (♀ 100 g vs 130 g).
func TestHranaChartsStatus(t *testing.T) {
	f := newHranaFarm(t)
	f.exec(`update guide_week set feed_g = 130 where guide_id = $1 and sex = 'F'`, f.guide)
	resp := f.hranaCharts(TableQuery{}, true)
	kg := chartOf(t, resp, ChartFeedKg)
	cs := statOf[ConsumptionStat](t, resp, StatConsumption)
	if kg.Status == nil || *kg.Status != calc.Abatere || cs.Status == nil || *cs.Status != calc.Abatere || rn(cs.DiffPct.F, 2) != "-23.08" {
		t.Errorf("kg status %v, consumption status %v diff %s", kg.Status, cs.Status, rn(cs.DiffPct.F, 2))
	}

	// A guide without week 22: that week's guide points are null with
	// no_guide, the chart is partial and the consumption guide is null.
	f.exec(`delete from guide_week where guide_id = $1 and week = 22`, f.guide)
	resp = f.hranaCharts(TableQuery{}, true)
	g := chartOf(t, resp, ChartFeedG)
	cs = statOf[ConsumptionStat](t, resp, StatConsumption)
	if !g.PartialGuide || guideText(at(t, seriesOf(t, g, SeriesF), 22), 0) != "null" || rowAt(t, g, 22).Reasons["F.guide"] != ReasonNoGuide ||
		cs.Guide.F != nil || cs.Reason != ReasonNoGuide || cs.Status != nil || cs.G.F == nil {
		t.Errorf("partial: feedG partial %v, consumption %+v", g.PartialGuide, cs)
	}

	// No guide at all: no band, no guide point, no status.
	f.exec(`update cycle set guide_id = null where id = $1`, f.cycle)
	resp = f.hranaCharts(TableQuery{}, true)
	g, kg = chartOf(t, resp, ChartFeedG), chartOf(t, resp, ChartFeedKg)
	cs = statOf[ConsumptionStat](t, resp, StatConsumption)
	ft := statOf[FeedTodayStat](t, resp, StatFeedToday)
	if !resp.NoGuide || !g.NoGuide || g.Band != nil || g.PartialGuide || at(t, seriesOf(t, g, SeriesF), 22).Guide != nil ||
		kg.Status != nil || cs.Guide.F != nil || cs.Status != nil || cs.Reason != "" || ft.GuideF != nil || ft.Status != nil || ft.Reason != "" {
		t.Errorf("no guide: feedG %+v, consumption %+v, feedToday %+v", g.Band, cs, ft)
	}
}

// TestHranaChartsViews: feedToday and feedDaysLeft only for the open cycle
// with a period that ends today; Livrări and Stoc on the farm view only;
// the viewer has no lei anywhere.
func TestHranaChartsViews(t *testing.T) {
	f := newHranaFarm(t)
	resp := f.hranaCharts(TableQuery{Period: Period{Kind: "interval", From: day(time.November, 1), To: day(time.November, 15)}}, true)
	diff(t, "period ending 15.11", []string{StatConsumption, StatDeliveries}, statIDs(resp))
	dl := statOf[DeliveriesStat](t, resp, StatDeliveries)
	if dl.Kg.String() != "2100" || dl.Note != "Lei fără cele 2 livrări fără preț (1\u202f100 kg)." {
		t.Errorf("deliveries 01–15.11: kg %s, note %q", dl.Kg, dl.Note)
	}

	resp = f.hranaCharts(TableQuery{View: "section", SectionID: f.secID("H5")}, true)
	diff(t, "H5 charts", []string{ChartFeedG, ChartFeedKg}, chartIDs(resp))
	diff(t, "H5 stats", []string{StatConsumption, StatFeedToday}, statIDs(resp))
	if ft := statOf[FeedTodayStat](t, resp, StatFeedToday); ft.Note != "" || rn(ft.F, 0) != "100" {
		t.Errorf("H5 feedToday %+v", ft)
	}
	resp = f.hranaCharts(TableQuery{View: "section", SectionID: f.secID("H7")}, true)
	if ft := statOf[FeedTodayStat](t, resp, StatFeedToday); ft.Note != "H7 goală din 14.11" || ft.F != nil {
		t.Errorf("H7 feedToday %+v", ft)
	}

	resp = f.hranaCharts(TableQuery{View: "series", SeriesID: &f.series}, true)
	diff(t, "series stats", []string{StatConsumption}, statIDs(resp))
	g := chartOf(t, resp, ChartFeedG)
	cs := statOf[ConsumptionStat](t, resp, StatConsumption)
	if g.Band != nil || at(t, seriesOf(t, g, SeriesF), 22).Guide != nil || cs.Guide.F != nil || cs.Status != nil || rn(cs.G.F, 0) != "4100" {
		t.Errorf("series: band %v, consumption %+v", g.Band, cs)
	}

	for _, q := range []TableQuery{{}, {View: "section", SectionID: f.secID("H5")}, {Period: Period{Kind: "weeks", Weeks: 1}}} {
		owner, viewer := f.hranaCharts(q, true), f.hranaCharts(q, false)
		noPricesJSON(t, viewer)
		// The viewer's is the owner's without the lei and the lei note.
		for i, st := range owner.Stats {
			if d, ok := st.(DeliveriesStat); ok {
				d.Lei, d.Note = nil, ""
				owner.Stats[i] = d
			}
		}
		diff(t, "viewer", asAny(t, owner), asAny(t, viewer))
	}
}

// TestHranaChartsStatements (plan M6-D6): the charts' reads plus the farm's
// deliveries and stock series, and with today the settings, the stock days
// and empty_since; the section and series views read nothing more.
func TestHranaChartsStatements(t *testing.T) {
	f := newHranaFarm(t)
	pool, st := tracedPool(t, f.d)
	base := []string{"CalcFarmCycles", "PeriodTableDays", "CalcGuideWeeks", "CalcSettings"}
	for _, x := range []struct {
		name string
		q    TableQuery
		want []string
	}{
		{"farm, today", TableQuery{View: "farm", FarmID: &f.farm},
			append(slices.Clone(base), "TablesFeedDeliveries", "CalcStockSeries", "CalcSettings", "CalcStockEnd", "CalcFeedDayComplete", "CalcConsumption", "CalcEmptySince")},
		{"farm, ending 17.11", TableQuery{View: "farm", FarmID: &f.farm, Period: Period{Kind: "interval", From: day(time.November, 1), To: day(time.November, 17)}},
			append(slices.Clone(base), "TablesFeedDeliveries", "CalcStockSeries")},
		{"section", TableQuery{View: "section", SectionID: f.secID("H5")}, append([]string{"PeriodTableSection"}, base...)},
	} {
		t.Run(x.name, func(t *testing.T) {
			x.q.Tab = tabHrana
			if _, err := BuildCharts(context.Background(), pool, Input{Query: x.q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms}); err != nil {
				t.Fatal(err)
			}
			diff(t, "statements", x.want, st.take())
		})
	}
}

// TestHranaChartsErrors: the charts refuse what the table refuses.
func TestHranaChartsErrors(t *testing.T) {
	f := newHranaFarm(t)
	_, err := BuildCharts(context.Background(), f.d.App, Input{Query: TableQuery{View: "farm", FarmID: &f.farm, Tab: tabHrana,
		Period: Period{Kind: "interval", From: day(time.November, 1), To: testdb.Today.AddDays(2)}}, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms})
	if !errors.Is(err, calc.ErrIntervalFuture) {
		t.Errorf("future interval: %v", err)
	}
}

// noPricesJSON fails when resp has a lei or price key or the lei note
// (plan M6-D5).
func noPricesJSON(t *testing.T, resp any) {
	t.Helper()
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"lei"`, `delivery.lei`, `price`, `pricePer`, `Lei fără`} {
		if strings.Contains(string(b), bad) {
			t.Errorf("viewer response has %s", bad)
		}
	}
}

func asAny(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
