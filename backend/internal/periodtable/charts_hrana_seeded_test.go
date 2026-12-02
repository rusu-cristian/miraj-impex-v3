package periodtable

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Hrană charts and Stats on the seed (plan M6 T8 criteria 1–2): the S4
// Hrană board at Hîrbovăț (Seria 2026, period=cycle) and the Telița
// "Hrană totală" of the S3 board (D46, Q9). The binary's TestMain is
// seed.Main (seeded_test.go).

func (s *seededViews) chartsAs(q TableQuery, prices bool) ChartsResponse {
	s.t.Helper()
	resp, err := BuildCharts(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: prices})
	if err != nil {
		s.t.Fatalf("BuildCharts(%+v): %v", q, err)
	}
	return resp
}

func TestSeededHranaCharts(t *testing.T) {
	s := newSeededViews(t)
	q := TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "hrana"}
	resp := s.chartsAs(q, true)
	diff(t, "charts", []string{ChartFeedG, ChartFeedKg, ChartStock}, chartIDs(resp))
	diff(t, "stats", []string{StatConsumption, StatDeliveries, StatFeedToday, StatFeedDaysLeft}, statIDs(resp))

	// feedG: the board's "Hrană față de ghid" chart.
	g := chartOf(t, resp, ChartFeedG)
	var got []string
	for _, k := range []int{20, 57, 58, 59} {
		f, m := at(t, seriesOf(t, g, SeriesF), k), at(t, seriesOf(t, g, SeriesM), k)
		got = append(got, itoa(k)+" "+rn(f.Value, 1)+" "+rn(m.Value, 1)+" guide "+guideText(f, 0)+" "+guideText(m, 0))
	}
	diff(t, "feedG", []string{"20 null 98 guide 103 106", "57 130.5 140.8 guide 158 154", "58 155.9 142.2 guide 158 155",
		"59 160 142.7 guide 157 156"}, got)
	if g.Band == nil || g.Band.Value.String() != "10" || g.PartialGuide || g.NoGuide || len(g.Table) != 40 {
		t.Errorf("feedG band %+v partial %v noGuide %v rows %d", g.Band, g.PartialGuide, g.NoGuide, len(g.Table))
	}

	// feedKg: per day; 18.11 is the board's "Hrană azi ♀ 2 303,2 · ♂ 154,7 kg".
	kg := chartOf(t, resp, ChartFeedKg)
	f := seriesOf(t, kg, SeriesF)
	last := f[len(f)-1]
	if len(f) != 270 || last.Date.String() != "2026-11-18" || rn(last.Value, 1) != "2303.2" ||
		rn(pointOn(t, seriesOf(t, kg, SeriesM), testdb.Today).Value, 1) != "154.7" || kg.Status == nil || *kg.Status != calc.InNorma {
		t.Errorf("feedKg: %d points, last %s %s, status %v", len(f), last.Date, rn(last.Value, 1), kg.Status)
	}

	// stock: Breeder 2 (♀) and Cocoși (♂) per day.
	st := chartOf(t, resp, ChartStock)
	got = nil
	for _, sr := range st.Series {
		got = append(got, sr.Label+" "+string(sr.Sex)+" 12.11 "+rn(pointOn(t, sr.Points, timex.MustDay(2026, time.November, 12)).Value, 1)+
			" 17.11 "+rn(pointOn(t, sr.Points, timex.MustDay(2026, time.November, 17)).Value, 1)+" 18.11 "+rn(sr.Points[len(sr.Points)-1].Value, 1))
	}
	diff(t, "stock", []string{"Breeder 2 F 12.11 21119.3 17.11 33968.1 18.11 31664.9", "Cocoși M 12.11 2948.9 17.11 1935.7 18.11 1781"}, got)

	// Stats: the board's "Consum · ciclu ♀ 1 079 145 · ♂ 79 749 kg" and
	// "Livrări · ciclu 1 189 640 kg … 9 562 437 lei".
	cs := statOf[ConsumptionStat](t, resp, StatConsumption)
	dl := statOf[DeliveriesStat](t, resp, StatDeliveries)
	got = []string{"kg " + rn(cs.Kg.F, 0) + " " + rn(cs.Kg.M, 0), "deliveries " + dl.Kg.String() + " lei " + rn(dl.Lei, 0), dl.Note}
	for _, d := range dl.ByType {
		got = append(got, d.Type+" "+string(d.Sex)+" "+d.Kg.String())
	}
	diff(t, "consumption, deliveries", []string{"kg 1079145 79749", "deliveries 1189640 lei 9562437",
		"Lei fără cele 2 livrări fără preț (15 160 kg).", "Breeder 2 F 1112110", "Cocoși M 77530"}, got)

	// feedToday and feedDaysLeft are the summary's (golden summary_hirbovat.json).
	raw, err := os.ReadFile(filepath.Join("..", "golden", "testdata", "farms", "summary_hirbovat.json"))
	if err != nil {
		t.Fatal(err)
	}
	var summary struct{ Stats []map[string]any }
	if err := json.Unmarshal(raw, &summary); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{StatFeedToday, StatFeedDaysLeft} {
		for _, want := range summary.Stats {
			if want["id"] == id {
				diff(t, id, want, asAny(t, findStat(t, resp, id)))
			}
		}
	}

	// SAPT 56–59: the board's foot (Livrări 69 100 kg, 466 100 lei).
	week4 := s.chartsAs(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "hrana", Period: Period{Kind: "weeks", Weeks: 4}}, true)
	dl = statOf[DeliveriesStat](t, week4, StatDeliveries)
	if dl.Kg.String() != "69100" || rn(dl.Lei, 0) != "466100" || dl.Note != "Lei fără livrarea fără preț din 12.11 (9 000 kg)." {
		t.Errorf("SAPT 56–59 deliveries %s, lei %s, note %q", dl.Kg, rn(dl.Lei, 0), dl.Note)
	}

	// The viewer: no lei anywhere (D5, D200), kg kept.
	viewer := s.chartsAs(q, false)
	noPricesJSON(t, viewer)
	if dl := statOf[DeliveriesStat](t, viewer, StatDeliveries); dl.Kg.String() != "1189640" || dl.Lei != nil {
		t.Errorf("viewer deliveries %+v", dl)
	}
}

func findStat(t *testing.T, resp ChartsResponse, id string) ChartStat {
	t.Helper()
	for _, st := range resp.Stats {
		if statID(st) == id {
			return st
		}
	}
	t.Fatalf("no stat %s", id)
	return nil
}

// TestSeededHranaTelita (criterion 2): "Hrană totală" of Telița, like for
// like (D46, Q9): Σ register g over the fed days (kg > 0, birds at the
// start) against Σ guide feed_g over the same days. The oracle is computed
// here from the extracts: the day's register g is 1000 × Σ kg ÷ Σ the birds
// each section's kg was rationed for (kg ÷ g), and on a day without a typed
// g (08.10) 1000 × kg ÷ the birds at the start (alive at the end of the day
// before). 07.10 is the placement day (no bird at the start), 26.02 has no
// ♀ kg: ♀ 141 fed days, ♂ 142, out of the 143 days with feed.
func TestSeededHranaTelita(t *testing.T) {
	s := newSeededViews(t)
	dir, err := testdb.ExtractsDir()
	if err != nil {
		t.Fatal(err)
	}
	var feed struct {
		Days []struct {
			Date     string
			Sapt     int
			KgF      *float64 `json:"kg_F"`
			KgM      *float64 `json:"kg_M"`
			Sections map[string]struct {
				Sex      string
				GPerBird *float64 `json:"g_per_bird"`
				Kg       *float64
			}
		}
	}
	var guideRows struct {
		Rows []struct {
			Week  int
			Sex   string
			FeedG *int64 `json:"feed_g"`
		}
	}
	var mortality struct {
		Rows []struct {
			Date       string
			Sex        string
			AliveSheet int `json:"alive_sheet"`
		}
	}
	for name, v := range map[string]any{"feed-daily-telita.json": &feed, "guide-growth.json": &guideRows, "mortality-telita-daily.json": &mortality} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	guideOf := map[string]int64{}
	for _, r := range guideRows.Rows {
		if r.FeedG != nil {
			guideOf[itoa(r.Week)+r.Sex] = *r.FeedG
		}
	}
	aliveEnd := map[string]int{}
	for _, r := range mortality.Rows {
		aliveEnd[r.Date+r.Sex] += r.AliveSheet
	}
	dec := func(f float64) decimal.Decimal { return decimal.NewFromFloat(f) }
	thousand := decimal.NewFromInt(1000)
	var kg, g, guide calc.PerSex[decimal.Decimal]
	feedDays := 0
	for i, d := range feed.Days {
		if (d.KgF != nil && *d.KgF > 0) || (d.KgM != nil && *d.KgM > 0) {
			feedDays++
		}
		for _, sex := range []string{"F", "M"} {
			dayKg := d.KgF
			if sex == "M" {
				dayKg = d.KgM
			}
			if dayKg == nil {
				continue
			}
			if sex == "F" {
				kg.F = kg.F.Add(dec(*dayKg))
			} else {
				kg.M = kg.M.Add(dec(*dayKg))
			}
			start := 0
			if i > 0 {
				start = aliveEnd[feed.Days[i-1].Date+sex]
			}
			if *dayKg <= 0 || start <= 0 {
				continue
			}
			var birds decimal.Decimal
			for _, sec := range d.Sections {
				if sec.Sex != sex || sec.Kg == nil || *sec.Kg == 0 {
					continue
				}
				if sec.GPerBird == nil {
					birds = decimal.NewFromInt(int64(start)) // no typed g: the birds at the start
					break
				}
				birds = birds.Add(thousand.Mul(dec(*sec.Kg)).Div(dec(*sec.GPerBird)))
			}
			dayG := thousand.Mul(dec(*dayKg)).Div(birds)
			dayGuide := decimal.NewFromInt(guideOf[itoa(d.Sapt)+sex])
			if sex == "F" {
				g.F, guide.F = g.F.Add(dayG), guide.F.Add(dayGuide)
			} else {
				g.M, guide.M = g.M.Add(dayG), guide.M.Add(dayGuide)
			}
		}
	}

	q := TableQuery{View: "farm", FarmID: s.id("farm:telita"), Tab: "hrana"}
	resp := s.chartsAs(q, true)
	diff(t, "stats (closed cycle: no feedToday)", []string{StatConsumption, StatDeliveries}, statIDs(resp))
	cs := statOf[ConsumptionStat](t, resp, StatConsumption)
	r4 := func(d decimal.Decimal) string { return d.Round(4).String() }
	diffF, diffM := calc.DeviationPct(&g.F, &guide.F), calc.DeviationPct(&g.M, &guide.M)
	diff(t, "consumption", []string{
		"kg 231420 33036", "days 143",
		"g " + r4(g.F) + " " + r4(g.M), "guide " + guide.F.String() + " " + guide.M.String(),
		"diff " + r4(*diffF) + " " + r4(*diffM), "status in_norma",
	}, []string{
		"kg " + rn(cs.Kg.F, 4) + " " + rn(cs.Kg.M, 4), "days " + itoa(cs.Days),
		"g " + rn(cs.G.F, 4) + " " + rn(cs.G.M, 4), "guide " + rn(cs.Guide.F, 4) + " " + rn(cs.Guide.M, 4),
		"diff " + rn(cs.DiffPct.F, 4) + " " + rn(cs.DiffPct.M, 4), "status " + string(*cs.Status),
	})
	if r4(kg.F) != "231420" || r4(kg.M) != "33036" || feedDays != 143 {
		t.Errorf("extract kg %s %s over %d days", kg.F, kg.M, feedDays)
	}
	// The figures as they come out (NOTES-verify M6 item 3): ♀ 8 413,9 g vs
	// 8 937, ♂ 10 154,4 vs 10 800. The board's 8 401 · 10 142 g leaves out
	// the day without a typed g (08.10) and its guide 9 065 · 10 835 counts
	// every one of the 143 days, 07.10 and ♀ 26.02 too (not like for like).
	diff(t, "rounded", []string{"8413.9 10154.4", "8937 10800"},
		[]string{rn(cs.G.F, 1) + " " + rn(cs.G.M, 1), rn(cs.Guide.F, 0) + " " + rn(cs.Guide.M, 0)})

	dl := statOf[DeliveriesStat](t, resp, StatDeliveries)
	if dl.Kg.String() != "263740" || len(dl.ByType) != 3 {
		t.Errorf("Telița deliveries %s, %d types", dl.Kg, len(dl.ByType))
	}
	st := chartOf(t, resp, ChartStock)
	for _, sr := range st.Series {
		if d := sr.Points[len(sr.Points)-1].Date; *d != timex.MustDay(2026, time.February, 28) {
			t.Errorf("stock %s ends %s", sr.Label, d)
		}
	}
	noPricesJSON(t, s.chartsAs(q, false))
}
