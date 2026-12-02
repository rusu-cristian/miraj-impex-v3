package periodtable

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The charts framework and the Păsări and Greutate charts on the hand-built
// farm T (build_test.go): statements, scopes, guide flags and Stats.

func (f *farmT) charts(q TableQuery) ChartsResponse {
	f.t.Helper()
	resp, err := f.chartsErr(q)
	if err != nil {
		f.t.Fatalf("BuildCharts(%+v): %v", q, err)
	}
	return resp
}

func (f *farmT) chartsErr(q TableQuery) (ChartsResponse, error) {
	if q.View == "" {
		q.View, q.FarmID = "farm", &f.farm
	}
	return BuildCharts(context.Background(), f.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true})
}

// secID is the id of section code, as a query parameter.
func (f *farmT) secID(code string) *uuid.UUID {
	id := f.sec[code]
	return &id
}

// TestBuildChartsStatements (criterion 6, plan M6-D6): the charts are the
// table page's reads over the whole period, plus the Păsări culls by reason.
func TestBuildChartsStatements(t *testing.T) {
	f := newFarmT(t)
	pool, st := tracedPool(t, f.d)
	run := func(t *testing.T, q TableQuery, want ...string) {
		t.Helper()
		q.View, q.FarmID = "farm", &f.farm
		if _, err := BuildCharts(context.Background(), pool, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms}); err != nil {
			t.Fatal(err)
		}
		if got := st.take(); !slices.Equal(got, want) {
			t.Errorf("statements %q, want %q", got, want)
		}
	}
	t.Run("pasari", func(t *testing.T) {
		run(t, TableQuery{Tab: tabPasari}, "CalcFarmCycles", "PeriodTableDays", "CalcGuideWeeks", "CalcSettings", "PeriodTableCullReasons")
	})
	t.Run("greutate with cycleId, detail ignored", func(t *testing.T) {
		run(t, TableQuery{Tab: tabGreutate, CycleID: &f.cycle, Detail: detailSections}, "CalcCycleByID", "PeriodTableDays", "CalcGuideWeeks", "CalcSettings")
	})
	t.Run("empty period", func(t *testing.T) {
		run(t, TableQuery{Tab: tabPasari, Period: Period{Kind: "interval", From: testdb.Today.AddDays(-400), To: testdb.Today.AddDays(-390)}}, "CalcFarmCycles")
	})
	t.Run("no guide", func(t *testing.T) {
		f.exec(`update cycle set guide_id = null where id = $1`, f.cycle)
		run(t, TableQuery{Tab: tabGreutate}, "CalcFarmCycles", "PeriodTableDays")
	})
	t.Run("rezumat has no charts", func(t *testing.T) {
		_, err := BuildCharts(context.Background(), pool, Input{Query: TableQuery{View: "farm", FarmID: &f.farm, Tab: tabRezumat},
			Today: testdb.Today, Now: testdb.Now()})
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("rezumat: %v, want ErrUnsupported", err)
		}
		if got := st.take(); len(got) != 0 {
			t.Errorf("rezumat ran %q", got)
		}
	})
}

func TestPasariChartsFarmT(t *testing.T) {
	f := newFarmT(t)
	resp := f.charts(TableQuery{Tab: tabPasari})
	if resp.Period.SaptFrom != 21 || resp.Period.SaptTo != 27 || resp.Scope.Label != "Total fermă" || resp.NoGuide {
		t.Errorf("scope %+v, period %+v, noGuide %v", resp.Scope, resp.Period, resp.NoGuide)
	}
	cum := chartOf(t, resp, ChartCumMortality)
	// The guide has no mortality_cum_pct: every guide point is null.
	p := at(t, seriesOf(t, cum, SeriesF), 27)
	if p.Guide == nil || *p.Guide != nil || !cum.PartialGuide || cum.NoGuide {
		t.Errorf("cumMortality SAPT 27 guide %v, partial %v, noGuide %v", p.Guide, cum.PartialGuide, cum.NoGuide)
	}
	// ♀ deaths 2 + 1 + 3 + 1 cull = 7 of 250 placed.
	if rn(p.Value, 2) != "2.8" {
		t.Errorf("cumMortality ♀ SAPT 27 = %s", rn(p.Value, 2))
	}
	cu := statOf[CullsStat](t, resp, StatCulls)
	if ip(cu.F) != "1" || len(cu.ByReason) != 1 || cu.ByReason[0] != (CullReason{Reason: "boala", F: 1}) {
		t.Errorf("culls %+v", cu)
	}
	tr := statOf[TransfersStat](t, resp, StatTransfers)
	if ip(tr.In.F) != "0" || ip(tr.Out.F) != "0" {
		t.Errorf("transfers %+v", tr)
	}
	cm := statOf[CumMortalityStat](t, resp, StatCumMortality)
	if cm.GuideF != nil || cm.Reason != ReasonNoGuide || cm.Status != nil || cm.Note == "" || ip(cm.Deaths.F) != "7" {
		t.Errorf("cumMortality stat %+v", cm)
	}

	// The H2 section (its own egg unit), emptied by the sale of 18.11: no
	// cull; its alive ends at 0.
	resp = f.charts(TableQuery{View: "section", SectionID: f.secID("H2"), Tab: tabPasari})
	cu = statOf[CullsStat](t, resp, StatCulls)
	so := statOf[CountStat](t, resp, StatSold)
	alive := seriesOf(t, chartOf(t, resp, ChartAlive), SeriesF)
	if resp.Scope.Label != "H2" || ip(cu.F) != "0" || len(cu.ByReason) != 0 || cu.ByReason == nil || ip(so.F) != "47" ||
		rn(alive[len(alive)-1].Value, 0) != "0" {
		t.Errorf("H2: label %q culls %+v sold %s alive end %s", resp.Scope.Label, cu, ip(so.F), rn(alive[len(alive)-1].Value, 0))
	}
	// The H1 hall: H1.1's cull.
	resp = f.charts(TableQuery{View: "section", SectionID: f.secID("H1"), Tab: tabPasari})
	if cu = statOf[CullsStat](t, resp, StatCulls); len(cu.ByReason) != 1 || ip(cu.F) != "1" {
		t.Errorf("H1 culls %+v", cu)
	}

	// A cycle without a guide: the guide lines are dropped and noGuide is set.
	f.exec(`update cycle set guide_id = null where id = $1`, f.cycle)
	resp = f.charts(TableQuery{Tab: tabPasari})
	cum = chartOf(t, resp, ChartCumMortality)
	if !resp.NoGuide || !cum.NoGuide || cum.PartialGuide || at(t, seriesOf(t, cum, SeriesF), 27).Guide != nil {
		t.Errorf("no guide: resp %v chart %v partial %v", resp.NoGuide, cum.NoGuide, cum.PartialGuide)
	}
	if _, ok := rowAt(t, cum, 27).Cells["F.guide"]; ok {
		t.Error("no guide: the table has a guide column")
	}
	b, err := json.Marshal(cum)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"guide"`) || !strings.Contains(string(b), `"band":null`) {
		t.Errorf("no guide chart JSON: %s", b)
	}
}

func TestGreutateChartsFarmT(t *testing.T) {
	f := weighFarmT(t)
	resp := f.charts(TableQuery{Tab: tabGreutate})
	w := chartOf(t, resp, ChartWeight)
	var got []string
	for _, s := range w.Series {
		for _, p := range s.Points {
			got = append(got, s.ID+" "+p.Date.String()+" "+rn(p.Value, 1)+" guide "+guideText(p, 0))
		}
	}
	// 05.11: H1.1 2 000 g × 98 ♀ and H2 1 900 g × 50 ♀ → 1 966,2; 06.11: H1.2.
	diff(t, "weight points", []string{"F 2026-11-05 1966.2 guide 1900", "F 2026-11-06 2100 guide 1900", "M 2026-11-06 2600 guide null"}, got)
	if !w.PartialGuide || w.NoGuide || w.Band == nil || w.Band.Value.String() != "5" || len(w.Table) != 2 {
		t.Errorf("weight chart partial %v noGuide %v band %+v rows %d", w.PartialGuide, w.NoGuide, w.Band, len(w.Table))
	}
	diff(t, "05.11 row reasons", map[string]string{"M": "no_weighing", "M.guide": "no_guide"}, w.Table[0].Reasons)
	got = nil
	for _, s := range chartOf(t, resp, ChartCV).Series {
		for _, p := range s.Points {
			got = append(got, s.ID+" "+p.Date.String()+" "+rn(p.Value, 1))
		}
	}
	// 05.11: only H2 has a CV.
	diff(t, "cv points", []string{"F 2026-11-05 10", "F 2026-11-06 8", "M 2026-11-06 9"}, got)

	ws := statOf[WeighingsStat](t, resp, StatWeighings)
	l := ws.Latest
	got = []string{"days " + itoa(ws.Days), "latest " + l.Date.String() + " " + itoa(l.Sapt) + " " + rn(l.F, 0) + " " + rn(l.M, 0) +
		" guide " + rn(l.GuideF, 0) + " " + rn(l.GuideM, 0) + " diff " + rn(l.DiffPctF, 2) + " " + rn(l.DiffPctM, 2) + " " + string(*l.Status) + " " + l.Reason,
		"cv " + rn(ws.CV.F, 0) + " " + rn(ws.CV.M, 0), "unif " + rn(ws.Unif.F, 0) + " " + rn(ws.Unif.M, 0), "sample " + ip(ws.Sample.F)}
	diff(t, "weighings", []string{"days 2", "latest 2026-11-06 25 2100 2600 guide 1900 null diff 10.53 null abatere no_guide",
		"cv 8 9", "unif 80 75", "sample null"}, got)

	// The H2 section: one weighing, of 05.11.
	resp = f.charts(TableQuery{View: "section", SectionID: f.secID("H2"), Tab: tabGreutate})
	if ws = statOf[WeighingsStat](t, resp, StatWeighings); ws.Days != 1 || rn(ws.Latest.F, 0) != "1900" || *ws.Latest.Status != calc.InNorma {
		t.Errorf("H2 weighings %+v", ws)
	}
}

// TestChartsEmpty: a farm without a cycle and a period before the cycle give
// the header with empty lists.
func TestChartsEmpty(t *testing.T) {
	f := newFarmT(t)
	resp := f.charts(TableQuery{Tab: tabPasari, Period: Period{Kind: "interval", From: day(time.September, 1), To: day(time.September, 10)}})
	if resp.Charts == nil || len(resp.Charts) != 0 || resp.Stats == nil || len(resp.Stats) != 0 || resp.Scope.CycleID == nil {
		t.Errorf("empty period: %+v", resp)
	}
	other := f.id(`insert into farm (name, name_key, type) values ('Ferma Z', 'ferma z', 'growth')`)
	resp = f.charts(TableQuery{View: "farm", FarmID: &other, Tab: tabGreutate})
	if len(resp.Charts) != 0 || resp.Stats == nil || resp.Period.Kind != "cycle" {
		t.Errorf("no cycle: %+v", resp)
	}
}
