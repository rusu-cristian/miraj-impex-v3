package periodtable

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Păsări and Greutate charts and Stats on the seed (T7 criteria 2–5):
// the S4 Păsări and Greutate boards' charts, the S3 series and Telița.

// charts builds the charts of q as the owner sees them.
func (s *seededViews) charts(q TableQuery) ChartsResponse {
	s.t.Helper()
	resp, err := BuildCharts(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true})
	if err != nil {
		s.t.Fatalf("BuildCharts(%+v): %v", q, err)
	}
	return resp
}

func chartOf(t *testing.T, resp ChartsResponse, id string) Chart {
	t.Helper()
	for _, c := range resp.Charts {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no chart %s in %d charts", id, len(resp.Charts))
	return Chart{}
}

func statOf[S ChartStat](t *testing.T, resp ChartsResponse, id string) S {
	t.Helper()
	for _, st := range resp.Stats {
		if s, ok := st.(S); ok && statID(st) == id {
			return s
		}
	}
	t.Fatalf("no stat %s of type %T", id, *new(S))
	return *new(S)
}

// statID reads a stat's id through its JSON.
func statID(st ChartStat) string {
	b, _ := json.Marshal(st)
	var v struct{ ID string }
	_ = json.Unmarshal(b, &v)
	return v.ID
}

// seriesOf is the series id of c.
func seriesOf(t *testing.T, c Chart, id string) []Point {
	t.Helper()
	for _, s := range c.Series {
		if s.ID == id {
			return s.Points
		}
	}
	t.Fatalf("chart %s has no series %s", c.ID, id)
	return nil
}

// at is the point of week k (axis sapt).
func at(t *testing.T, pts []Point, k int) Point {
	t.Helper()
	for _, p := range pts {
		if p.Sapt == k {
			return p
		}
	}
	t.Fatalf("no point at SAPT %d", k)
	return Point{}
}

// rowAt is the table row of week k.
func rowAt(t *testing.T, c Chart, k int) ChartRow {
	t.Helper()
	for _, r := range c.Table {
		if r.Sapt == k {
			return r
		}
	}
	t.Fatalf("chart %s: no table row at SAPT %d", c.ID, k)
	return ChartRow{}
}

// rn is n rounded to places decimals as text, "null" for nil.
func rn(n *num.Num, places int32) string {
	if n == nil {
		return "null"
	}
	return num.Round(n.Decimal(), places).String()
}

// guideText is a point's guide: "absent", "null" or its value at places.
func guideText(p Point, places int32) string {
	if p.Guide == nil {
		return "absent"
	}
	return rn(*p.Guide, places)
}

func ip(p *int) string {
	if p == nil {
		return "null"
	}
	return itoa(*p)
}

func TestSeededPasariCharts(t *testing.T) {
	s := newSeededViews(t)
	resp := s.charts(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "pasari"})
	if resp.NoGuide || resp.Period.SaptFrom != 20 || resp.Period.SaptTo != 59 {
		t.Errorf("noGuide %v, period %+v", resp.NoGuide, resp.Period)
	}
	var ids []string
	for _, c := range resp.Charts {
		ids = append(ids, c.ID+" "+c.Axis+" "+c.Unit)
	}
	diff(t, "charts", []string{"alive date count", "deaths sapt count", "cumMortality sapt pct"}, ids)

	cum := chartOf(t, resp, ChartCumMortality)
	f, m := seriesOf(t, cum, SeriesF), seriesOf(t, cum, SeriesM)
	var got []string
	for _, k := range []int{58, 59} {
		got = append(got, itoa(k)+" "+rn(at(t, f, k).Value, 2)+" "+rn(at(t, m, k).Value, 2)+" guide "+guideText(at(t, f, k), 2))
	}
	for _, k := range []int{20, 21, 22, 23} {
		got = append(got, itoa(k)+" guide "+guideText(at(t, f, k), 2)+" "+rowAt(t, cum, k).Reasons["F.guide"])
	}
	diff(t, "cumMortality", []string{"58 5.62 34.66 guide 7.15", "59 5.66 34.66 guide 7.25",
		"20 guide null no_guide", "21 guide null no_guide", "22 guide null no_guide", "23 guide 0.25 "}, got)
	if !cum.PartialGuide || cum.NoGuide || cum.Band != nil || len(f) != 40 || len(cum.Table) != 40 {
		t.Errorf("cumMortality partial %v noGuide %v band %v, %d points, %d rows", cum.PartialGuide, cum.NoGuide, cum.Band, len(f), len(cum.Table))
	}
	if at(t, m, 59).Guide != nil {
		t.Error("♂ cumMortality has a guide line")
	}
	// SAPT 20 has no ♀ yet (they arrive in SAPT 21): no base, so null (§5.5),
	// and the guide starts at SAPT 23 (null, not absent).
	b, err := json.Marshal(cum.Series[0].Points[:4])
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"sapt":20,"value":null,"guide":null},{"sapt":21,"value":0.0223,"guide":null},`; !strings.HasPrefix(string(b), want) {
		t.Errorf("cumMortality ♀ JSON = %s, want prefix %s", b, want)
	}
	if c := rowAt(t, cum, 59).Cells; rn(c["F"], 2) != "5.66" || rn(c["F.guide"], 2) != "7.25" {
		t.Errorf("cumMortality table SAPT 59 = %v", c)
	}

	alive := chartOf(t, resp, ChartAlive)
	if pts := seriesOf(t, alive, SeriesF); len(pts) != 270 || pts[269].Date.String() != "2026-11-18" || rn(pts[269].Value, 0) != "12561" {
		t.Errorf("alive ♀: %d points, last %+v", len(pts), pts[len(pts)-1])
	}
	got = nil
	for _, k := range []int{20, 21, 56, 59} {
		c := rowAt(t, alive, k).Cells
		got = append(got, itoa(k)+" "+rn(c["F"], 0)+" "+rn(c["M"], 0))
	}
	diff(t, "alive at week end", []string{"20 0 3024", "21 26877 2961", "56 25668 2018", "59 12561 794"}, got)

	deaths := chartOf(t, resp, ChartDeaths)
	got = nil
	for _, k := range []int{56, 57, 58, 59} {
		got = append(got, itoa(k)+" "+rn(at(t, seriesOf(t, deaths, SeriesF), k).Value, 0)+" "+rn(at(t, seriesOf(t, deaths, SeriesM), k).Value, 0))
	}
	diff(t, "deaths per week (mortality + culls)", []string{"56 228 35", "57 260 34", "58 36 8", "59 10 0"}, got)

	// Stats (criterion 3).
	d := statOf[CountStat](t, resp, StatDeaths)
	cm := statOf[CumMortalityStat](t, resp, StatCumMortality)
	cu := statOf[CullsStat](t, resp, StatCulls)
	sx := statOf[CountStat](t, resp, StatSexingErrors)
	so := statOf[CountStat](t, resp, StatSold)
	tr := statOf[TransfersStat](t, resp, StatTransfers)
	got = []string{
		"deaths " + ip(d.F) + " " + ip(d.M),
		"cum " + rn(cm.F, 2) + " " + rn(cm.M, 2) + " guide " + rn(cm.GuideF, 2) + " " + string(*cm.Status) + " " + cm.Note +
			" deaths " + ip(cm.Deaths.F) + " " + ip(cm.Deaths.M),
		"culls " + ip(cu.F) + " " + ip(cu.M),
		"sexing " + ip(sx.F) + " " + ip(sx.M),
		"sold " + ip(so.F) + " " + ip(so.M),
		"transfers in " + ip(tr.In.F) + " " + ip(tr.In.M) + " out " + ip(tr.Out.F) + " " + ip(tr.Out.M),
	}
	for _, r := range cu.ByReason {
		got = append(got, "reason "+r.Reason+" "+itoa(r.F)+" "+itoa(r.M))
	}
	diff(t, "Păsări stats", []string{
		"deaths 1521 1048",
		"cum 5.66 34.66 guide 7.25 in_norma (ghid din intrarea în ouat) deaths 1521 1048",
		"culls 4 3", "sexing 0 0", "sold 12801 1182", "transfers in 26883 3024 out 0 0",
		"reason boala 2 2", "reason schiopatare 1 1", "reason altul 1 0",
	}, got)
	var ord []string
	for _, st := range resp.Stats {
		ord = append(ord, statID(st))
	}
	diff(t, "stat order", []string{"deaths", "cumMortality", "culls", "sexingErrors", "sold", "transfers"}, ord)

	// Stats follow the period: weeks:4 is SAPT 56–59.
	resp = s.charts(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "pasari", Period: Period{Kind: "weeks", Weeks: 4}})
	d = statOf[CountStat](t, resp, StatDeaths)
	cu = statOf[CullsStat](t, resp, StatCulls)
	tr = statOf[TransfersStat](t, resp, StatTransfers)
	cm = statOf[CumMortalityStat](t, resp, StatCumMortality)
	got = []string{"deaths " + ip(d.F) + " " + ip(d.M), "culls " + ip(cu.F) + " " + ip(cu.M), "transfers in " + ip(tr.In.F) + " " + ip(tr.In.M),
		"cum " + rn(cm.F, 2) + " deaths " + ip(cm.Deaths.F)}
	for _, r := range cu.ByReason {
		got = append(got, "reason "+r.Reason+" "+itoa(r.F)+" "+itoa(r.M))
	}
	diff(t, "Păsări stats SAPT 56–59", []string{"deaths 534 77", "culls 0 1", "transfers in 0 0", "cum 5.66 deaths 1521", "reason schiopatare 0 1"}, got)
	if n := len(seriesOf(t, chartOf(t, resp, ChartAlive), SeriesF)); n != 23 {
		t.Errorf("weeks:4 alive points = %d, want 23 (27.10–18.11)", n)
	}
}

func TestSeededPasariChartsSeries(t *testing.T) {
	s := newSeededViews(t)
	resp := s.charts(TableQuery{View: "series", SeriesID: s.id("series:Seria 2026")})
	if resp.NoGuide || resp.Scope.Label != "Total serie" || resp.Period.SaptFrom != 1 || resp.Period.SaptTo != 59 {
		t.Errorf("noGuide %v, scope %+v, period %+v", resp.NoGuide, resp.Scope, resp.Period)
	}
	cum := chartOf(t, resp, ChartCumMortality)
	p59 := at(t, seriesOf(t, cum, SeriesF), 59)
	got := []string{"59 " + rn(p59.Value, 2) + " " + rn(at(t, seriesOf(t, cum, SeriesM), 59).Value, 2) + " guide " + guideText(p59, 2)}
	alive := chartOf(t, resp, ChartAlive)
	for _, k := range []int{20, 21, 59} {
		r := rowAt(t, alive, k)
		got = append(got, itoa(k)+" "+r.Farm+" "+rn(r.Cells["F"], 0)+" "+rn(r.Cells["M"], 0))
	}
	diff(t, "series", []string{"59 7.92 36.67 guide absent", "20 Telița · Hîrbovăț 27103 3590",
		"21 Telița · Hîrbovăț 26877 2961", "59 Hîrbovăț 12561 794"}, got)
	if cum.NoGuide || cum.PartialGuide || cum.Band != nil || rowAt(t, cum, 59).Cells["F.guide"] != nil {
		t.Errorf("series cumMortality: noGuide %v partial %v band %v", cum.NoGuide, cum.PartialGuide, cum.Band)
	}
	if _, ok := rowAt(t, cum, 59).Cells["F.guide"]; ok {
		t.Error("series cumMortality table has a guide column")
	}
	cm := statOf[CumMortalityStat](t, resp, StatCumMortality)
	if rn(cm.F, 2) != "7.92" || rn(cm.M, 2) != "36.67" || cm.GuideF != nil || cm.Status != nil || cm.Reason != "" || ip(cm.Deaths.F) != "2225" {
		t.Errorf("series cumMortality stat = %+v (deaths %s)", cm, ip(cm.Deaths.F))
	}
	so := statOf[CountStat](t, resp, StatSold)
	cu := statOf[CullsStat](t, resp, StatCulls)
	if ip(so.F) != "12801" || ip(so.M) != "1182" || ip(cu.F) != "4" || ip(cu.M) != "3" {
		t.Errorf("series sold %s %s, culls %s %s", ip(so.F), ip(so.M), ip(cu.F), ip(cu.M))
	}

	// Seria 2025 (no flock count): the register's deaths only.
	resp = s.charts(TableQuery{View: "series", SeriesID: s.id("series:Seria 2025")})
	var ids []string
	for _, c := range resp.Charts {
		ids = append(ids, c.ID)
	}
	diff(t, "Seria 2025 charts", []string{"deaths"}, ids)
	d := statOf[CountStat](t, resp, StatDeaths)
	cm = statOf[CumMortalityStat](t, resp, StatCumMortality)
	if ip(d.F) != "6948" || ip(d.M) != "1596" || cm.F != nil || cm.Deaths.F != nil {
		t.Errorf("Seria 2025 deaths %s %s, cum %+v", ip(d.F), ip(d.M), cm)
	}
}

func TestSeededGreutateCharts(t *testing.T) {
	s := newSeededViews(t)
	resp := s.charts(TableQuery{View: "farm", FarmID: s.id("farm:telita"), Tab: "greutate"})
	w := chartOf(t, resp, ChartWeight)
	f := seriesOf(t, w, SeriesF)
	last := f[len(f)-1]
	if len(f) != 20 || len(w.Table) != 20 || rn(last.Value, 1) != "2530.7" || guideText(last, 0) != "2370" {
		t.Errorf("Telița weight: %d points, %d rows, last %s guide %s", len(f), len(w.Table), rn(last.Value, 1), guideText(last, 0))
	}
	if w.NoGuide || w.Band == nil || w.Band.Kind != BandPct || w.Band.Value.String() != "5" || w.Axis != AxisDate || w.Unit != UnitG {
		t.Errorf("Telița weight chart: noGuide %v band %+v axis %s unit %s", w.NoGuide, w.Band, w.Axis, w.Unit)
	}
	var ids []string
	for _, c := range resp.Charts {
		ids = append(ids, c.ID)
	}
	diff(t, "Greutate charts", []string{"weight", "cv", "uniformity"}, ids)
	cv := seriesOf(t, chartOf(t, resp, ChartCV), SeriesF)
	unif := seriesOf(t, chartOf(t, resp, ChartUniformity), SeriesF)
	// Two of the 20 weighing days have no CV and no uniformity in the register.
	if len(cv) != 18 || len(unif) != 18 || rn(cv[17].Value, 1) != "7.8" || rn(unif[17].Value, 1) != "80" || cv[17].Guide != nil {
		t.Errorf("Telița cv %d points, last %s; unif last %s", len(cv), rn(cv[len(cv)-1].Value, 1), rn(unif[len(unif)-1].Value, 1))
	}
	ws := statOf[WeighingsStat](t, resp, StatWeighings)
	if ws.Days != 20 || ws.Latest == nil || ws.Latest.Date.String() != "2026-02-24" || ws.Latest.Sapt != 21 ||
		rn(ws.Latest.F, 1) != "2530.7" || rn(ws.Latest.GuideF, 0) != "2370" || rn(ws.Latest.DiffPctF, 1) != "6.8" ||
		ws.Latest.Status == nil || *ws.Latest.Status != calc.Abatere || ws.Sample.F != nil || ws.SampleShare.F != nil {
		t.Errorf("Telița weighings = %+v, latest %+v", ws, ws.Latest)
	}

	resp = s.charts(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "greutate"})
	w = chartOf(t, resp, ChartWeight)
	f = seriesOf(t, w, SeriesF)
	m := seriesOf(t, w, SeriesM)
	if len(f) != 1 || f[0].Date.String() != "2026-11-10" || rn(f[0].Value, 0) != "3960" || guideText(f[0], 0) != "null" ||
		len(m) != 1 || rn(m[0].Value, 0) != "4870" || w.NoGuide || !w.PartialGuide {
		t.Errorf("Hîrbovăț weight: F %+v M %+v noGuide %v partial %v", f, m, w.NoGuide, w.PartialGuide)
	}
	diff(t, "Hîrbovăț weight table reasons", map[string]string{"F.guide": "no_guide", "M.guide": "no_guide"}, w.Table[0].Reasons)
	ws = statOf[WeighingsStat](t, resp, StatWeighings)
	got := []string{
		"days " + itoa(ws.Days), "latest " + ws.Latest.Date.String() + " " + itoa(ws.Latest.Sapt) + " " + rn(ws.Latest.F, 0) + " " + rn(ws.Latest.M, 0) +
			" guide " + rn(ws.Latest.GuideF, 0) + " " + ws.Latest.Reason,
		"cv " + rn(ws.CV.F, 1) + " " + rn(ws.CV.M, 1), "unif " + rn(ws.Unif.F, 0) + " " + rn(ws.Unif.M, 0),
		"sample " + ip(ws.Sample.F) + " " + ip(ws.Sample.M), "share " + rn(ws.SampleShare.F, 1) + " " + rn(ws.SampleShare.M, 1),
	}
	diff(t, "Hîrbovăț weighings", []string{"days 1", "latest 2026-11-10 58 3960 4870 guide null no_guide", "cv 8.1 9.4", "unif 79 74",
		"sample 60 40", "share 1.4 11.7"}, got)
	if ws.Latest.Status != nil {
		t.Errorf("Hîrbovăț latest status = %v", *ws.Latest.Status)
	}

	// A period without a weighing: no point, the stat says no_weighing.
	resp = s.charts(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "greutate",
		Period: Period{Kind: "interval", From: timex.MustDay(2026, 11, 11), To: timex.MustDay(2026, 11, 18)}})
	ws = statOf[WeighingsStat](t, resp, StatWeighings)
	if ws.Days != 0 || ws.Latest != nil || ws.Reason != ReasonNoWeighing || len(seriesOf(t, chartOf(t, resp, ChartWeight), SeriesF)) != 0 {
		t.Errorf("no weighing: %+v", ws)
	}
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "null]") || strings.Contains(string(b), ":null,\"table\"") || slices.Contains(strings.Split(string(b), ","), `"points":null`) {
		t.Errorf("a null list: %s", b)
	}
}
