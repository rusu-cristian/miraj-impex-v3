package series_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/series"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The panels' tab Stats (Q15, M6 T11): after the §7.6 stats, consumption on
// a cycle with feed rows, deaths on a cycle without a flock count, eggs,
// incPct and eggWeight on a laying cycle, weighings on a growth one, each
// equal to its tab's /api/charts Stat over the whole cycle.

// tabStats are the panel's Stats after its §7.6 ones (the farm summary's),
// by id, in order.
func (s seeded) tabStats(t *testing.T, p series.FarmPanel, farm uuid.UUID) ([]string, map[string]periodtable.ChartStat) {
	t.Helper()
	cycle := p.Cycle.ID
	_, n := s.summaryStats(t, farm, &cycle)
	var ids []string
	byID := map[string]periodtable.ChartStat{}
	for _, st := range p.Stats[n:] {
		cs, ok := st.(periodtable.ChartStat)
		if !ok {
			t.Fatalf("tab stat %T is not a periodtable.ChartStat", st)
		}
		id := idOf(t, cs)
		ids = append(ids, id)
		byID[id] = cs
	}
	return ids, byID
}

// idOf is a Stat's "id".
func idOf(t *testing.T, st any) string {
	t.Helper()
	var v struct{ ID string }
	if err := json.Unmarshal([]byte(jsonOf(t, st)), &v); err != nil {
		t.Fatal(err)
	}
	return v.ID
}

// sameAsCharts fails unless every tab Stat equals the one of its tab's
// charts for the farm's cycle (period=cycle), as the owner gets them.
func (s seeded) sameAsCharts(t *testing.T, name string, p series.FarmPanel, farm uuid.UUID, stats map[string]periodtable.ChartStat) {
	t.Helper()
	tabOf := map[string]string{
		periodtable.StatDeaths: "pasari", periodtable.StatConsumption: "hrana", periodtable.StatWeighings: "greutate",
		periodtable.StatEggs: "productie", periodtable.StatIncPct: "productie", periodtable.StatEggWeight: "productie",
	}
	cycle := p.Cycle.ID
	for id, got := range stats {
		res, err := periodtable.BuildCharts(t.Context(), s.d.App, periodtable.Input{
			Query: periodtable.TableQuery{View: "farm", FarmID: &farm, CycleID: &cycle, Tab: tabOf[id], Period: periodtable.Period{Kind: calc.PeriodCycle}},
			Today: testdb.Today, Now: testdb.Now(), Prices: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		var want string
		for _, st := range res.Stats {
			if idOf(t, st) == id {
				want = jsonOf(t, st)
			}
		}
		if g := jsonOf(t, got); g != want {
			t.Errorf("%s %s = %s\nwant the charts' %s", name, id, g, want)
		}
	}
}

// TestPanelTabStatsSeria2026: the S3 board's Telița "Greutate ♀ la transfer
// 2 531 g · +6,8%" and "Hrană totală" (like for like, D46: the T8 oracle,
// not the board's −7,3 %), and Hîrbovăț's eggs in the cycle.
func TestPanelTabStatsSeria2026(t *testing.T) {
	s := newSeeded(t)
	res := s.page(t, owner(), s.s26)
	telita, hirbovat := res.Farms[0].(series.FarmPanel), res.Farms[1].(series.FarmPanel)

	ids, st := s.tabStats(t, telita, s.telita)
	if got, want := strings.Join(ids, ","), "consumption,weighings"; got != want {
		t.Fatalf("Telița tab stats = %s, want %s", got, want)
	}
	c := st[periodtable.StatConsumption].(periodtable.ConsumptionStat)
	if c.Kg.F == nil || c.Kg.M == nil || c.Kg.F.Decimal().String() != "231420" || c.Kg.M.Decimal().String() != "33036" || c.Days != 143 {
		t.Errorf("Telița consumption kg / days = %s, want 231 420 · 33 036 kg over 143 days", jsonOf(t, c))
	}
	if c.G.F == nil || c.G.M == nil || c.Guide.F == nil || c.Guide.M == nil || c.DiffPct.F == nil || c.DiffPct.M == nil ||
		c.G.F.Decimal().StringFixed(2) != "8413.85" || c.G.M.Decimal().StringFixed(2) != "10154.44" ||
		c.Guide.F.Decimal().String() != "8937" || c.Guide.M.Decimal().String() != "10800" ||
		c.DiffPct.F.Decimal().StringFixed(2) != "-5.85" || c.DiffPct.M.Decimal().StringFixed(2) != "-5.98" ||
		c.Status == nil || *c.Status != calc.InNorma {
		t.Errorf("Telița consumption = %s, want g 8 413,85 · 10 154,44 vs 8 937 · 10 800 (−5,85 · −5,98 %%, în normă)", jsonOf(t, c))
	}
	w := st[periodtable.StatWeighings].(periodtable.WeighingsStat)
	if l := w.Latest; l == nil || l.Date != day("2026-02-24") || l.Sapt != 21 || l.F == nil || l.GuideF == nil || l.DiffPctF == nil ||
		l.F.Decimal().StringFixed(1) != "2530.7" || l.GuideF.Decimal().String() != "2370" || l.DiffPctF.Decimal().StringFixed(1) != "6.8" ||
		l.Status == nil || *l.Status != calc.Abatere {
		t.Errorf("Telița weighings = %s, want 24.02.2026 SAPT 21 ♀ 2 530,7 vs 2 370 g (+6,8 %%, abatere)", jsonOf(t, w))
	}
	s.sameAsCharts(t, "Telița", telita, s.telita, st)

	ids, st = s.tabStats(t, hirbovat, s.hirbovat)
	if got, want := strings.Join(ids, ","), "consumption,eggs,incPct,eggWeight"; got != want {
		t.Fatalf("Hîrbovăț tab stats = %s, want %s", got, want)
	}
	if e := st[periodtable.StatEggs].(periodtable.EggsStat); e.Total != 5073155 {
		t.Errorf("Hîrbovăț eggs = %s, want 5 073 155", jsonOf(t, e))
	}
	if g := st[periodtable.StatEggWeight].(periodtable.EggWeightStat); g.G == nil || g.Sapt == nil || *g.Sapt != 59 || g.G.Decimal().StringFixed(1) != "66.1" {
		t.Errorf("Hîrbovăț eggWeight = %s, want SAPT 59 66,1 g", jsonOf(t, g))
	}
	s.sameAsCharts(t, "Hîrbovăț", hirbovat, s.hirbovat, st)
}

// TestPanelTabStatsSeria2025: the closed-series board's Hîrbovăț panel
// ("Ouă în ciclu 4 606 935 · 300 zile", "Incubabile 94,9 % · 4 371 341",
// "Masă medie ou · SAPT 65 69,9 g", the mortality without the emptying,
// ♂ 1 596 per the lead's correction); no consumption (no feed row).
func TestPanelTabStatsSeria2025(t *testing.T) {
	s := newSeeded(t)
	res := s.page(t, owner(), s.s25)
	h := res.Farms[1].(series.FarmPanel)
	ids, st := s.tabStats(t, h, s.hirbovat)
	if got, want := strings.Join(ids, ","), "deaths,eggs,incPct,eggWeight"; got != want {
		t.Fatalf("tab stats = %s, want %s", got, want)
	}
	if got, want := jsonOf(t, st[periodtable.StatDeaths]), `{"id":"deaths","F":6948,"M":1596}`; got != want {
		t.Errorf("deaths = %s, want %s", got, want)
	}
	if e := st[periodtable.StatEggs].(periodtable.EggsStat); e.Total != 4606935 || e.Days != 300 {
		t.Errorf("eggs = %s, want 4 606 935 over 300 days", jsonOf(t, e))
	}
	if i := st[periodtable.StatIncPct].(periodtable.IncPctStat); i.Pct == nil || i.Pct.Decimal().StringFixed(1) != "94.9" || i.Eggs != 4371341 {
		t.Errorf("incPct = %s, want 94,9 %% (4 371 341)", jsonOf(t, i))
	}
	if g := st[periodtable.StatEggWeight].(periodtable.EggWeightStat); g.G == nil || g.Sapt == nil || *g.Sapt != 65 || g.G.Decimal().StringFixed(1) != "69.9" {
		t.Errorf("eggWeight = %s, want SAPT 65 69,9 g", jsonOf(t, g))
	}
	s.sameAsCharts(t, "Hîrbovăț", h, s.hirbovat, st)
}

// TestPanelTabStatsViewer: a viewer of Hîrbovăț gets the owner's tab Stats
// on that panel, and no lei or price key anywhere on the page (D200).
func TestPanelTabStatsViewer(t *testing.T) {
	s := newSeeded(t)
	for _, id := range []uuid.UUID{s.s26, s.s25} {
		viewer := s.page(t, viewerOf(s.hirbovat), id)
		own := s.page(t, owner(), id)
		vp, op := panelOf(t, viewer, s.hirbovat), panelOf(t, own, s.hirbovat)
		vIDs, vStats := s.tabStats(t, vp, s.hirbovat)
		oIDs, oStats := s.tabStats(t, op, s.hirbovat)
		if strings.Join(vIDs, ",") != strings.Join(oIDs, ",") || jsonOf(t, vStats) != jsonOf(t, oStats) {
			t.Errorf("viewer tab stats %v = %s, want the owner's %v = %s", vIDs, jsonOf(t, vStats), oIDs, jsonOf(t, oStats))
		}
		var body any
		if err := json.Unmarshal([]byte(jsonOf(t, viewer)), &body); err != nil {
			t.Fatal(err)
		}
		if keys := priceKeys(body, ""); len(keys) > 0 {
			t.Errorf("viewer page has price keys %v", keys)
		}
	}
}

// panelOf is the page's panel of farm.
func panelOf(t *testing.T, res series.PageResponse, farm uuid.UUID) series.FarmPanel {
	t.Helper()
	for _, p := range res.Farms {
		if fp, ok := p.(series.FarmPanel); ok && fp.Farm.ID == farm {
			return fp
		}
	}
	t.Fatalf("no panel of %s in %s", farm, jsonOf(t, res.Farms))
	return series.FarmPanel{}
}

// priceKeys are the paths of the keys of v that name a price.
func priceKeys(v any, path string) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "lei") || strings.Contains(lk, "price") || strings.Contains(lk, "cost") {
				out = append(out, path+"."+k)
			}
			out = append(out, priceKeys(x, path+"."+k)...)
		}
	case []any:
		for _, x := range v {
			out = append(out, priceKeys(x, path+"[]")...)
		}
	}
	return out
}
