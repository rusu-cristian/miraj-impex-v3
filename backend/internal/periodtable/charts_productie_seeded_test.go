package periodtable

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Producție charts and Stats on the seed (plan M6 T8 criteria 3–4): the
// S4 Producție board at Hîrbovăț (Seria 2026), and Seria 2025 (no flock
// count) against eggs-hirbovat-prev-daily.json. The binary's TestMain is
// seed.Main (seeded_test.go).

func TestSeededProductieCharts(t *testing.T) {
	s := newSeededViews(t)
	farm := s.id("farm:hirbovat")
	resp := s.charts(TableQuery{View: "farm", FarmID: farm, Tab: "productie"})
	diff(t, "charts", []string{ChartLay, ChartEggWeight, ChartIncPct}, chartIDs(resp))

	lay, ew, inc := chartOf(t, resp, ChartLay), chartOf(t, resp, ChartEggWeight), chartOf(t, resp, ChartIncPct)
	var got []string
	for _, k := range []int{30, 56, 57, 58, 59} {
		p := at(t, seriesOf(t, lay, SeriesF), k)
		e := at(t, seriesOf(t, ew, SeriesF), k)
		got = append(got, itoa(k)+" lay "+rn(p.Value, 1)+" guide "+guideText(p, 1)+" egg "+rn(e.Value, 1)+" guide "+guideText(e, 1)+
			" inc "+rn(at(t, seriesOf(t, inc, SeriesF), k).Value, 1))
	}
	diff(t, "Producție charts", []string{
		"30 lay 90.3 guide 88.1 egg 57.2 guide null inc 95.5",
		"56 lay 65.2 guide 61.1 egg 67.5 guide null inc 98.3",
		"57 lay 27.6 guide 59.9 egg 67.1 guide null inc 98.7",
		"58 lay 30.4 guide 58.8 egg 66.6 guide null inc 96.3",
		"59 lay 40.4 guide 57.6 egg 66.1 guide null inc 92.5",
	}, got)
	if lay.Band == nil || lay.Band.Kind != BandPts || lay.Band.Value.String() != "3" || lay.NoGuide || !ew.PartialGuide || ew.NoGuide {
		t.Errorf("lay band %+v noGuide %v; eggWeight partial %v", lay.Band, lay.NoGuide, ew.PartialGuide)
	}

	// The lay chart is WeekSeries (the Rezumat readout series, golden 23).
	week, err := WeekSeries(context.Background(), s.d.App, *farm, s.cycleOf(t, "hirbovat", "Seria 2026"), calc.Period{}, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	pts := seriesOf(t, lay, SeriesF)
	if len(week) != len(pts) {
		t.Fatalf("WeekSeries %d weeks, lay %d points", len(week), len(pts))
	}
	for i, w := range week {
		if w.Sapt != pts[i].Sapt || rnD(w.Lay) != rn(pts[i].Value, 6) || rnD(w.Guide) != guideText(pts[i], 6) {
			t.Errorf("SAPT %d: WeekSeries %s / %s, lay %s / %s", w.Sapt, rnD(w.Lay), rnD(w.Guide), rn(pts[i].Value, 6), guideText(pts[i], 6))
		}
	}

	eggs := statOf[EggsStat](t, resp, StatEggs)
	pk := statOf[PeakStat](t, resp, StatPeak)
	es := statOf[EggWeightStat](t, resp, StatEggWeight)
	// Golden 23: SAPT 30, 168 122 eggs ÷ 186 088 hen-days.
	peak := decimal.NewFromInt(168122).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(186088))
	if eggs.Total != 5073155 || pk.Sapt == nil || *pk.Sapt != 30 || !pk.Pct.Decimal().Equal(peak) ||
		es.Sapt == nil || *es.Sapt != 59 || rn(es.G, 1) != "66.1" {
		t.Errorf("eggs %d, peak %v %v (want %s), egg weight %v %v", eggs.Total, pk.Sapt, pk.Pct, peak, es.Sapt, es.G)
	}

	// SAPT 56–59 (27.10–18.11, 23 days): the board's foot (226 472 eggs, 41,6 % vs 59,9, −18,3 pct;
	// incubabile 221 189, 97,7 %).
	resp = s.charts(TableQuery{View: "farm", FarmID: farm, Tab: "productie", Period: Period{Kind: "weeks", Weeks: 4}})
	eggs = statOf[EggsStat](t, resp, StatEggs)
	ls := statOf[LayStat](t, resp, StatLay)
	is := statOf[IncPctStat](t, resp, StatIncPct)
	diff(t, "SAPT 56–59 stats", []string{"eggs 226472 days 23", "lay 41.6 guide 59.9 diff -18.3 abatere", "inc 221189 97.7"},
		[]string{"eggs " + itoa(eggs.Total) + " days " + itoa(eggs.Days),
			"lay " + rn(ls.Pct, 1) + " guide " + rn(ls.Guide, 1) + " diff " + rn(ls.DiffPts, 1) + " " + string(*ls.Status),
			"inc " + itoa(is.Eggs) + " " + rn(is.Pct, 1)})
}

// TestSeededProductieChartsSeria2025: Seria 2025 has no flock count (no
// lay chart, lay null with no_flock_count, no peak); its eggs, incubabile
// and SAPT 65 egg weight are the extract's (S3 Seria 2025 panel).
func TestSeededProductieChartsSeria2025(t *testing.T) {
	s := newSeededViews(t)
	cycle := s.cycleOf(t, "hirbovat", "Seria 2025").ID
	resp := s.charts(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), CycleID: &cycle, Tab: "productie"})
	diff(t, "charts", []string{ChartEggWeight, ChartIncPct}, chartIDs(resp))
	eggs := statOf[EggsStat](t, resp, StatEggs)
	ls := statOf[LayStat](t, resp, StatLay)
	pk := statOf[PeakStat](t, resp, StatPeak)
	is := statOf[IncPctStat](t, resp, StatIncPct)
	es := statOf[EggWeightStat](t, resp, StatEggWeight)
	diff(t, "Seria 2025 stats", []string{"eggs 4606935 days 300", "lay null no_flock_count", "peak null", "inc 4371341 94.9", "egg 65 69.9"},
		[]string{"eggs " + itoa(eggs.Total) + " days " + itoa(eggs.Days), "lay " + rn(ls.Pct, 1) + " " + ls.Reason,
			"peak " + rn(pk.Pct, 1), "inc " + itoa(is.Eggs) + " " + rn(is.Pct, 1), "egg " + ip(es.Sapt) + " " + rn(es.G, 1)})
	if ls.Guide != nil || ls.Status != nil || chartOf(t, resp, ChartEggWeight).Band != nil {
		t.Errorf("Seria 2025 lay %+v", ls)
	}
}

// cycleOf is the seeded cycle of farm (name key) in series.
func (s *seededViews) cycleOf(t *testing.T, farm, series string) calc.CycleInfo {
	t.Helper()
	id := s.lookup(`select c.id from cycle c join farm f on f.id = c.farm_id join series s on s.id = c.series_id
		where f.name_key = $1 and s.name = $2`, farm, series)
	cycles, err := calc.FarmCycles(context.Background(), s.d.App, s.lookup(`select id from farm where name_key = $1`, farm))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cycles {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no cycle %s %s", farm, series)
	return calc.CycleInfo{}
}

// rnD is d rounded to 6 decimals as text, "null" for nil.
func rnD(d *decimal.Decimal) string {
	if d == nil {
		return "null"
	}
	return d.Round(6).String()
}
