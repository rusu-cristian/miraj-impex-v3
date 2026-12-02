package series

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// panelTabIDs are the ids of a panel's Stats after its §7.6 ones (Q15), and
// those Stats by id.
func panelTabIDs(t *testing.T, p FarmPanel) (string, map[string]periodtable.ChartStat) {
	t.Helper()
	var ids []string
	byID := map[string]periodtable.ChartStat{}
	tab := false
	for _, st := range p.Stats {
		if _, ok := st.(farms.Stat); ok {
			if tab {
				t.Fatalf("%s: a §7.6 stat after the tab Stats", p.Farm.Name)
			}
			continue
		}
		tab = true
		cs, ok := st.(periodtable.ChartStat)
		if !ok {
			t.Fatalf("%s: stat %T", p.Farm.Name, st)
		}
		b, err := json.Marshal(cs)
		if err != nil {
			t.Fatal(err)
		}
		var v struct{ ID string }
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
		byID[v.ID] = cs
	}
	return strings.Join(ids, ","), byID
}

// TestBuildPagePanelTabStats: the hand-built panels' tab Stats follow their
// §7.6 stats: Alfa (growth, no feed row) only weighings; Beta (laying, feed
// and eggs) consumption, eggs, incPct, eggWeight; Gama (laying, nothing
// entered) eggs, incPct and eggWeight without consumption, at zero.
func TestBuildPagePanelTabStats(t *testing.T) {
	f := newFixture(t)
	e := f.id(`insert into entry (kind, farm_id, date, created_by) values ('weighing', $1, '2026-01-05', $2)`, f.alfa, f.user)
	f.exec(`insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g) values ($1, $2, $3, '2026-01-05', 'F', 1500)`,
		e, f.alfa, f.sec[f.alfa])
	e = f.id(`insert into entry (kind, farm_id, date, created_by) values ('daily', $1, '2026-03-02', $2)`, f.beta, f.user)
	f.exec(`insert into egg_production (entry_id, farm_id, section_id, date, floor_eggs, cat1, cat2, cat3, hatching_eggs, avg_egg_weight_g)
		values ($1, $2, $3, '2026-03-02', 1, 1, 2, 0, 47, 60)`, e, f.beta, f.sec[f.beta])
	ft := f.id(`insert into feed_type (name, name_key) values ('Breeder S', 'breeder s')`)
	e = f.id(`insert into entry (kind, farm_id, date, created_by) values ('feed_daily', $1, '2026-03-02', $2)`, f.beta, f.user)
	f.exec(`insert into feed_allocation (entry_id, farm_id, section_id, date, sex, feed_type_id, g_per_bird)
		values ($1, $2, $3, '2026-03-02', 'F', $4, 100)`, e, f.beta, f.sec[f.beta], ft)

	res := f.mustPage(owner(), f.s)
	want := map[string]string{"Alfa": "weighings", "Beta": "consumption,eggs,incPct,eggWeight", "Gama": "eggs,incPct,eggWeight", "Delta": ""}
	stats := map[string]map[string]periodtable.ChartStat{}
	for _, p := range res.Farms {
		fp := p.(FarmPanel)
		ids, byID := panelTabIDs(t, fp)
		if ids != want[fp.Farm.Name] {
			t.Errorf("%s tab stats = %q, want %q", fp.Farm.Name, ids, want[fp.Farm.Name])
		}
		stats[fp.Farm.Name] = byID
	}
	if w, _ := stats["Alfa"][periodtable.StatWeighings].(periodtable.WeighingsStat); w.Days != 1 || w.Latest == nil ||
		w.Latest.F == nil || w.Latest.F.Decimal().String() != "1500" || w.Latest.Date != day(2026, time.January, 5) {
		t.Errorf("Alfa weighings = %+v, want 05.01.2026 ♀ 1 500 g", w)
	}
	if c, _ := stats["Beta"][periodtable.StatConsumption].(periodtable.ConsumptionStat); c.Kg.F == nil || c.Days != 1 {
		t.Errorf("Beta consumption = %+v, want ♀ kg over one day", c)
	}
	if e, _ := stats["Beta"][periodtable.StatEggs].(periodtable.EggsStat); e.Total != 50 || e.Days != 1 {
		t.Errorf("Beta eggs = %+v, want 50 (Cat. 1–3 + incubabile) on one day", e)
	}
	if g, _ := stats["Beta"][periodtable.StatEggWeight].(periodtable.EggWeightStat); g.G == nil || g.G.Decimal().String() != "60" {
		t.Errorf("Beta eggWeight = %+v, want 60 g", g)
	}
	if e, _ := stats["Gama"][periodtable.StatEggs].(periodtable.EggsStat); e.Total != 0 || e.Days != 0 {
		t.Errorf("Gama eggs = %+v, want 0", e)
	}
	if g, _ := stats["Gama"][periodtable.StatEggWeight].(periodtable.EggWeightStat); g.G != nil || g.Sapt != nil {
		t.Errorf("Gama eggWeight = %+v, want null", g)
	}
}

// TestPanelStatIDs: deaths only without a flock count; the laying and
// growth Stats by cycle type.
func TestPanelStatIDs(t *testing.T) {
	for _, x := range []struct {
		t       dbq.FarmType
		noFlock bool
		want    string
	}{
		{dbq.FarmTypeLaying, false, "consumption,eggs,incPct,eggWeight"},
		{dbq.FarmTypeLaying, true, "deaths,consumption,eggs,incPct,eggWeight"},
		{dbq.FarmTypeGrowth, false, "consumption,weighings"},
	} {
		if got := strings.Join(panelStatIDs(x.t, x.noFlock), ","); got != x.want {
			t.Errorf("panelStatIDs(%s, %v) = %s, want %s", x.t, x.noFlock, got, x.want)
		}
	}
}

// TestPanelTabStatsErrors: a read that fails fails the panel, wrapped (a
// cycle of another farm is calc.ErrNoCycle).
func TestPanelTabStatsErrors(t *testing.T) {
	f := newFixture(t)
	var alfaCycle uuid.UUID
	if err := f.d.App.QueryRow(context.Background(), `select id from cycle where farm_id = $1`, f.alfa).Scan(&alfaCycle); err != nil {
		t.Fatal(err)
	}
	in := Input{Principal: owner(), SeriesID: f.s, Today: testdb.Today, Now: testdb.Now()}
	_, err := panelTabStats(t.Context(), f.d.App, in, f.beta, alfaCycle, dbq.FarmTypeLaying, false)
	if !errors.Is(err, calc.ErrNoCycle) || !strings.HasPrefix(err.Error(), "tab stats: ") {
		t.Errorf("err = %v, want tab stats: calc.ErrNoCycle", err)
	}
}
