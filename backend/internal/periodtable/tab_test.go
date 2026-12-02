package periodtable

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// tabDouble is a test-double tab (plan T3 criterion 5): it shows what the
// framework hands a tab. Group "t" has the scope's level and cumulated
// figures; group "e" (Record oua, laying only) its egg figures. The first
// leaf's label is the tab context it was built in.
type tabDouble struct{}

const tabDoubleName = "test-double"

func init() { registerTab(tabDoubleName, tabDouble{}) }

func (tabDouble) groups(c tabCtx) []Group {
	ctx := fmt.Sprintf("%s|%s|detail=%v|hall=%s|variant=%d|noGuide=%v|prices=%v", c.view, c.scope, c.detail, c.hall, c.variant, c.noGuide, c.prices)
	gs := []Group{{ID: "t", Record: GroupAlive, Label: "T", Scope: scopeFarm, Leaves: []Leaf{
		{ID: "t.alive.F", Label: ctx, Kind: KindLevel}, {ID: "t.alive.M", Kind: KindLevel},
		{ID: "t.base.F", Kind: KindCount}, {ID: "t.base.M", Kind: KindCount},
		{ID: "t.cum.F", Kind: KindCount}, {ID: "t.cum.M", Kind: KindCount},
		{ID: "t.sold", Kind: KindCount}, {ID: "t.placed", Kind: KindCount},
	}}}
	if c.variant != variantGrowth {
		gs = append(gs, Group{ID: "e", Record: ChipEggs, Label: "E", Scope: scopeFarm, Leaves: []Leaf{
			{ID: "e.eggs", Kind: KindCount}, {ID: "e.hens", Kind: KindLevel},
		}})
	}
	return gs
}

func (tabDouble) cells(w *cellWriter, a acc, r rowCtx) {
	w.level("t.alive.F", numInt(a.last.AliveEnd.F))
	w.level("t.alive.M", numInt(a.last.AliveEnd.M))
	w.set("t.base.F", numInt(a.last.Base.F))
	w.set("t.base.M", numInt(a.last.Base.M))
	w.set("t.cum.F", numInt(a.last.CumDeaths.F))
	w.set("t.cum.M", numInt(a.last.CumDeaths.M))
	w.set("t.sold", numInt(a.r.Sold.F+a.r.Sold.M))
	w.set("t.placed", numInt(a.sum.Placed.F+a.sum.Placed.M))
	w.set("e.eggs", numInt(a.r.Eggs))
	w.level("e.hens", numInt(a.first.HensStart))
}

func (tabDouble) notes(c tabCtx) []string { return []string{"double " + c.view} }

// newTabFarms is leafFarms (scope_test.go) with Seria L's two cycles: Ferma
// B (growth) 01.10–10.10, Ferma A (laying) from 10.10, open. Seria L is
// placed 01.10.2026 at age 0, so SAPT k runs from 01.10 + 7(k − 1): SAPT 2 =
// 08–14.10, SAPT 3 = 15–21.10, SAPT 4 = 22–28.10, SAPT 7 = 12–18.11.
func newTabFarms(t *testing.T) *leafFarms {
	t.Helper()
	f := newLeafFarms(t)
	f.exec(`insert into cycle (series_id, farm_id, start_date, end_date, started_by, ended_by)
		values ($1, $2, $3, $4, 'auto', 'emptied')`, f.series, f.b, oct(1), oct(10))
	f.exec(`insert into cycle (series_id, farm_id, start_date, started_by) values ($1, $2, $3, 'auto')`, f.series, f.a, oct(10))
	return f
}

func (f *leafFarms) table(q TableQuery, farms calc.FarmFilter) (TableResponse, error) {
	if q.Tab == "" {
		q.Tab = tabDoubleName
	}
	return Build(context.Background(), f.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: farms, Prices: true})
}

func (f *leafFarms) mustTable(q TableQuery, farms calc.FarmFilter) TableResponse {
	f.t.Helper()
	resp, err := f.table(q, farms)
	if err != nil {
		f.t.Fatalf("Build(%+v): %v", q, err)
	}
	return resp
}

// groupHeads are the groups as "id label scope emptySince [ctx]".
func groupHeads(resp TableResponse, sections map[string]uuid.UUID) []string {
	byID := map[string]string{"farm": "farm"}
	for code, id := range sections {
		byID[id.String()] = code
	}
	var out []string
	for _, g := range resp.Groups {
		since := "-"
		if g.EmptySince != nil {
			since = g.EmptySince.String()
		}
		head := g.ID + " " + g.Label + " " + byID[g.Scope] + " " + since
		if g.Leaves[0].Label != "" && g.Record != ChipEggs {
			head += " [" + g.Leaves[0].Label + "]"
		}
		out = append(out, head)
	}
	return out
}

func weekOf(t *testing.T, resp TableResponse, sapt int) WeekRow {
	t.Helper()
	for _, w := range resp.Weeks {
		if w.Sapt == sapt {
			return w
		}
	}
	t.Fatalf("no SAPT %d in %d weeks", sapt, len(resp.Weeks))
	return WeekRow{}
}

func dayOf(t *testing.T, w WeekRow, d int) DayRow {
	t.Helper()
	for _, r := range w.Days {
		if r.Date == oct(d) || r.Date == day(11, d) {
			return r
		}
	}
	t.Fatalf("no day %d in SAPT %d", d, w.Sapt)
	return DayRow{}
}

// TestDetailGroups (D7, T3 criterion 6) on Ferma A: hall H1 (H1.1, H1.2),
// section S2, hall H3 (H3.1), emptied by the sale of 20.10.
func TestDetailGroups(t *testing.T) {
	f := newTabFarms(t)
	farm := TableQuery{View: "farm", FarmID: &f.a}

	t.Run("halls, page 1", func(t *testing.T) {
		q := farm
		q.Detail = "halls"
		resp := f.mustTable(q, calc.FarmFilter{})
		diff(t, "groups", []string{
			"t T farm - [farm|farm|detail=false|hall=|variant=0|noGuide=true|prices=true]", "e E farm -",
			"t@H1 H1 H1 - [farm|hall|detail=true|hall=|variant=0|noGuide=true|prices=true]", "e@H1 H1 H1 -",
			"t@S2 S2 S2 - [farm|section|detail=true|hall=|variant=0|noGuide=true|prices=true]", "e@S2 S2 S2 -",
			"t@H3 H3 H3 2026-10-20 [farm|hall|detail=true|hall=|variant=0|noGuide=true|prices=true]", "e@H3 H3 H3 2026-10-20",
		}, groupHeads(resp, f.sec))
		var leaves []string
		for _, l := range resp.Groups[2].Leaves {
			leaves = append(leaves, l.ID)
		}
		diff(t, "t@H1 leaves", []string{"t.alive.F@H1", "t.alive.M@H1", "t.base.F@H1", "t.base.M@H1", "t.cum.F@H1",
			"t.cum.M@H1", "t.sold@H1", "t.placed@H1"}, leaves)

		// SAPT 7 (12–18.11): the farm, H1 and S2 at the end of 18.11; H3,
		// empty since 20.10 (before the loaded days: calc.EmptySince), has no
		// cells, only reasons["*@H3"].
		w := weekOf(t, resp, 7)
		diff(t, "SAPT 7", []string{
			"t.alive.F=247", "t.alive.M=19", "t.base.F=280", "t.base.M=20", "t.cum.F=3", "t.cum.M=1",
			"t.alive.F@H1=237", "t.base.F@H1=250", "t.base.M@H1=20", "t.cum.F@H1=3",
			"t.alive.F@S2=10", "t.base.F@S2=10", "t.alive.F@H3=absent", "t.sold@H3=absent",
		}, cellsOf(w.Cells, "t.alive.F", "t.alive.M", "t.base.F", "t.base.M", "t.cum.F", "t.cum.M",
			"t.alive.F@H1", "t.base.F@H1", "t.base.M@H1", "t.cum.F@H1",
			"t.alive.F@S2", "t.base.F@S2", "t.alive.F@H3", "t.sold@H3"))
		diff(t, "SAPT 7 reasons", map[string]string{"*@H3": "empty_since:2026-10-20"}, w.Reasons)
		if r := dayOf(t, w, 18).Reasons; r["*@H3"] != "empty_since:2026-10-20" {
			t.Errorf("18.11 reasons = %v", r)
		}
		diff(t, "totals reasons", map[string]string{"*@H3": "empty_since:2026-10-20"}, resp.Totals.Reasons)
		diff(t, "notes", []string{"double farm"}, resp.Notes)
	})

	t.Run("halls, the week H3 empties", func(t *testing.T) {
		q := farm
		q.Detail, q.Before = "halls", intp(4)
		resp := f.mustTable(q, calc.FarmFilter{})
		// SAPT 3 (15–21.10) started before 20.10: its counts keep their sums,
		// its level cells are null with the reason. 20.10 itself shows 0.
		w := weekOf(t, resp, 3)
		diff(t, "SAPT 3 H3", []string{"t.alive.F@H3=null", "t.alive.M@H3=null", "t.sold@H3=30", "t.placed@H3=0", "e.hens@H3=null"},
			cellsOf(w.Cells, "t.alive.F@H3", "t.alive.M@H3", "t.sold@H3", "t.placed@H3", "e.hens@H3"))
		for _, key := range []string{"t.alive.F@H3", "t.alive.M@H3", "e.hens@H3"} {
			if w.Reasons[key] != "empty_since:2026-10-20" {
				t.Errorf("SAPT 3 reasons[%s] = %q", key, w.Reasons[key])
			}
		}
		if _, ok := w.Reasons["*@H3"]; ok {
			t.Error("SAPT 3 has reasons[*@H3]: it started before H3 emptied")
		}
		d20 := dayOf(t, w, 20)
		diff(t, "20.10 H3", []string{"t.alive.F@H3=0", "t.sold@H3=30", "e.hens@H3=30"},
			cellsOf(d20.Cells, "t.alive.F@H3", "t.sold@H3", "e.hens@H3"))
		d21 := dayOf(t, w, 21)
		if d21.Reasons["*@H3"] != "empty_since:2026-10-20" || cell(d21.Cells, "t.sold@H3") != "absent" {
			t.Errorf("21.10 H3: reasons %v, sold %s", d21.Reasons, cell(d21.Cells, "t.sold@H3"))
		}
		// SAPT 2 (10–14.10): H3 placed on 12.10.
		diff(t, "SAPT 2 H3", []string{"t.alive.F@H3=30", "t.placed@H3=30", "t.base.F@H3=30"},
			cellsOf(weekOf(t, resp, 2).Cells, "t.alive.F@H3", "t.placed@H3", "t.base.F@H3"))
		if resp.Start == nil || resp.Start.Label != "Începutul ciclului · SAPT 2" {
			t.Errorf("start = %+v", resp.Start)
		}
	})

	t.Run("sections", func(t *testing.T) {
		q := farm
		q.Detail, q.Before, q.Grain = "sections", intp(4), "week"
		resp := f.mustTable(q, calc.FarmFilter{})
		var ids []string
		for _, g := range resp.Groups {
			if g.Record != ChipEggs {
				ids = append(ids, g.ID+" "+g.Leaves[0].Label)
			}
		}
		diff(t, "groups, tree order", []string{
			"t farm|farm|detail=false|hall=|variant=0|noGuide=true|prices=true",
			"t@H1.1 farm|compartment|detail=true|hall=H1|variant=0|noGuide=true|prices=true",
			"t@H1.2 farm|compartment|detail=true|hall=H1|variant=0|noGuide=true|prices=true",
			"t@S2 farm|section|detail=true|hall=|variant=0|noGuide=true|prices=true",
			"t@H3.1 farm|compartment|detail=true|hall=H3|variant=0|noGuide=true|prices=true",
		}, ids)
		// A compartment's egg figures are its hall's (Q5): H1's 100 eggs of
		// 20.10 on H1.1 and on H1.2, with reasons["*@H1.1"] = "hall_eggs".
		w := weekOf(t, resp, 3)
		diff(t, "SAPT 3", []string{"e.eggs=100", "e.eggs@H1.1=100", "e.eggs@H1.2=100", "e.eggs@S2=0",
			"t.base.F@H1.1=150", "t.base.F@H1.2=130", "t.alive.F@H3.1=null"},
			cellsOf(w.Cells, "e.eggs", "e.eggs@H1.1", "e.eggs@H1.2", "e.eggs@S2", "t.base.F@H1.1", "t.base.F@H1.2", "t.alive.F@H3.1"))
		for _, k := range []string{"*@H1.1", "*@H1.2", "*@H3.1"} {
			if w.Reasons[k] != "hall_eggs" {
				t.Errorf("SAPT 3 reasons[%s] = %q, want hall_eggs", k, w.Reasons[k])
			}
		}
		if _, ok := w.Reasons["*@S2"]; ok {
			t.Error("S2 (its own egg unit) is marked hall_eggs")
		}
		if w.Days != nil {
			t.Error("grain=week has day rows")
		}
	})

	t.Run("a growth farm has no egg group", func(t *testing.T) {
		q := TableQuery{View: "farm", FarmID: &f.b, Detail: "sections"}
		resp := f.mustTable(q, calc.FarmFilter{})
		diff(t, "groups", []string{
			"t T farm - [farm|farm|detail=false|hall=|variant=1|noGuide=true|prices=true]",
			"t@B1 B1 B1 2026-10-10 [farm|section|detail=true|hall=|variant=1|noGuide=true|prices=true]",
		}, groupHeads(resp, f.sec))
	})

	t.Run("refused", func(t *testing.T) {
		for _, q := range []TableQuery{
			{View: "farm", FarmID: &f.a, Tab: "rezumat", Detail: "halls"},
			{View: "farm", FarmID: &f.a, Detail: "hale"},
			{View: "section", SectionID: ptr(f.sec["H1"]), Detail: "halls"},
			{View: "series", SeriesID: &f.series, Detail: "sections"},
			{View: "series", SeriesID: &f.series, Tab: "rezumat"},
			{View: "farm", FarmID: &f.a, Tab: "consum"},
		} {
			if _, err := f.table(q, calc.AllFarms); !errors.Is(err, ErrUnsupported) {
				t.Errorf("%+v: err = %v, want ErrUnsupported", q, err)
			}
		}
	})
}

func ptr[T any](v T) *T { return &v }

// TestSectionView (T3 criterion 4) on Ferma A.
func TestSectionView(t *testing.T) {
	f := newTabFarms(t)
	section := func(code string) TableQuery {
		return TableQuery{View: "section", SectionID: ptr(f.sec[code]), Before: intp(4)}
	}

	// A hall is its compartments summed; the chips are its own records (Q19).
	resp := f.mustTable(section("H1"), calc.AllFarms)
	h1 := f.sec["H1"]
	diff(t, "scope", Scope{View: "section", FarmID: &f.a, SectionID: &h1, CycleID: resp.Scope.CycleID, SeriesID: &f.series, Label: "H1"}, resp.Scope)
	diff(t, "H1 chips", []string{"mortalitate", "sacrificare", "transfer", "populare", "hrana", "cantarire", "oua"}, resp.Chips)
	diff(t, "H1 groups", []string{"t T farm - [section|hall|detail=false|hall=|variant=0|noGuide=true|prices=true]", "e E farm -"},
		groupHeads(resp, f.sec))
	diff(t, "H1 SAPT 3", []string{"t.alive.F=237", "t.base.F=250", "t.cum.F=3", "t.cum.M=1", "e.eggs=100"},
		cellsOf(weekOf(t, resp, 3).Cells, "t.alive.F", "t.base.F", "t.cum.F", "t.cum.M", "e.eggs"))
	diff(t, "H1 notes", []string{"double section"}, resp.Notes)
	if resp.Period.WeeksTotal != 6 || resp.Period.SaptFrom != 2 {
		t.Errorf("period = %+v", resp.Period)
	}

	// A compartment shows its hall's eggs, with the note (Q5).
	resp = f.mustTable(section("H1.1"), calc.AllFarms)
	if resp.Scope.Label != "H1.1" {
		t.Errorf("label %q", resp.Scope.Label)
	}
	diff(t, "H1.1 chips", []string{"mortalitate", "sacrificare", "transfer", "hrana", "cantarire", "oua"}, resp.Chips)
	w := weekOf(t, resp, 3)
	diff(t, "H1.1 SAPT 3", []string{"t.alive.F=118", "t.base.F=150", "e.eggs=100"}, cellsOf(w.Cells, "t.alive.F", "t.base.F", "e.eggs"))
	diff(t, "H1.1 SAPT 3 reasons", map[string]string{"*": "hall_eggs"}, w.Reasons)
	diff(t, "H1.1 notes", []string{"double section", "ouăle se numără pe hală (H1)"}, resp.Notes)

	// A section without parent and children is its own egg unit.
	resp = f.mustTable(section("S2"), calc.AllFarms)
	diff(t, "S2 chips", []string{"mortalitate", "transfer", "hrana"}, resp.Chips)
	diff(t, "S2 groups", []string{"t T farm - [section|section|detail=false|hall=|variant=0|noGuide=true|prices=true]", "e E farm -"},
		groupHeads(resp, f.sec))
	if w := weekOf(t, resp, 3); w.Reasons != nil || cell(w.Cells, "t.alive.F") != "10" {
		t.Errorf("S2 SAPT 3 = %v %v", w.Cells, w.Reasons)
	}

	// An emptied hall: its rows after 20.10 have reasons["*"] only.
	resp = f.mustTable(TableQuery{View: "section", SectionID: ptr(f.sec["H3"])}, calc.AllFarms)
	diff(t, "H3 chips", []string{"populare", "vanzare"}, resp.Chips)
	w = weekOf(t, resp, 7)
	if len(w.Cells) != 0 || w.Reasons["*"] != "empty_since:2026-10-20" {
		t.Errorf("H3 SAPT 7 = %v %v", w.Cells, w.Reasons)
	}

	// Errors: an unknown section, another farm's, another farm's cycle.
	if _, err := f.table(TableQuery{View: "section", SectionID: ptr(uuid.New())}, calc.AllFarms); !errors.Is(err, ErrSectionNotFound) {
		t.Errorf("unknown section: %v", err)
	}
	if _, err := f.table(section("H1"), calc.FarmFilter{IDs: []uuid.UUID{f.b}}); !errors.Is(err, ErrFarmForbidden) {
		t.Errorf("another farm's section: %v", err)
	}
	if _, err := f.table(section("H1"), calc.FarmFilter{IDs: []uuid.UUID{f.a}}); err != nil {
		t.Errorf("own farm's section: %v", err)
	}
	var cycleB uuid.UUID
	if err := f.d.App.QueryRow(context.Background(), `select id from cycle where farm_id = $1`, f.b).Scan(&cycleB); err != nil {
		t.Fatal(err)
	}
	q := section("H1")
	q.CycleID = &cycleB
	if _, err := f.table(q, calc.AllFarms); !errors.Is(err, calc.ErrNoCycle) {
		t.Errorf("another farm's cycle: %v", err)
	}

	// A tab the cycle doesn't have: Ferma B is a growth farm.
	layingTabs = append(layingTabs, tabDoubleName)
	t.Cleanup(func() { layingTabs = slices.DeleteFunc(layingTabs, func(s string) bool { return s == tabDoubleName }) })
	if _, err := f.table(TableQuery{View: "section", SectionID: ptr(f.sec["B1"])}, calc.AllFarms); !errors.Is(err, ErrTabNotForCycle) {
		t.Errorf("a laying tab on a growth cycle: %v", err)
	}
	if _, err := f.table(section("H1"), calc.AllFarms); err != nil {
		t.Errorf("a laying tab on a laying cycle: %v", err)
	}
}

// TestSeriesView (T3 criterion 5) on Seria L: Ferma B (growth, 01–10.10),
// then Ferma A (laying, from 10.10), 7 weeks.
func TestSeriesView(t *testing.T) {
	f := newTabFarms(t)
	series := TableQuery{View: "series", SeriesID: &f.series}

	resp := f.mustTable(series, calc.AllFarms)
	diff(t, "scope", Scope{View: "series", SeriesID: &f.series, Label: "Total serie"}, resp.Scope)
	diff(t, "period", PeriodInfo{Kind: "cycle", Label: "Seria L", SaptFrom: 1, SaptTo: 7, From: oct(1), To: testdb.Today, WeeksTotal: 7}, resp.Period)
	diff(t, "groups", []string{"t T farm - [series|series|detail=false|hall=|variant=0|noGuide=true|prices=true]", "e E farm -"},
		groupHeads(resp, f.sec))
	if resp.NoGuide {
		t.Error("noGuide on the series view")
	}
	diff(t, "more", &More{Before: 4, Remaining: 3, Label: "Încarcă încă 3 săptămâni · SAPT 4–7 · 4 din 7"}, resp.More)
	// Ferma B's cycle ended before the page: its birds still count in the
	// cumulants (placed 200 · 20, mortality 5), the transfer B → A nets to 0.
	w := weekOf(t, resp, 7)
	diff(t, "SAPT 7", []string{"t.alive.F=247", "t.alive.M=19", "t.base.F=330", "t.base.M=20", "t.cum.F=8", "t.cum.M=1"},
		cellsOf(w.Cells, "t.alive.F", "t.alive.M", "t.base.F", "t.base.M", "t.cum.F", "t.cum.M"))
	if w.Farm != "Ferma A" || dayOf(t, w, 18).Farm != "Ferma A" || resp.Totals.Farm != "Ferma A" {
		t.Errorf("farm column: week %q, day %q, totals %q", w.Farm, dayOf(t, w, 18).Farm, resp.Totals.Farm)
	}
	diff(t, "notes", []string{"double series"}, resp.Notes)

	// The first weeks and the series start note.
	q := series
	q.Before, q.FromSapt = intp(4), intp(1)
	resp = f.mustTable(q, calc.AllFarms)
	if resp.More != nil || resp.Start == nil || resp.Start.Label != "Începutul seriei · SAPT 1" || resp.Totals.Label != "Total SAPT 1–7" {
		t.Errorf("more %+v, start %+v, totals %q", resp.More, resp.Start, resp.Totals.Label)
	}
	w2 := weekOf(t, resp, 2)
	got := []string{weekOf(t, resp, 1).Farm, w2.Farm, dayOf(t, w2, 9).Farm, dayOf(t, w2, 10).Farm, dayOf(t, w2, 11).Farm, resp.Totals.Farm}
	diff(t, "farm column", []string{"Ferma B", "Ferma B · Ferma A", "Ferma B", "Ferma B · Ferma A", "Ferma A", "Ferma B · Ferma A"}, got)
	// Each bird counted once across the transfer of 10.10 (B → A ♀ 150 ♂ 20,
	// then B sells its last ♀ 45).
	diff(t, "09–11.10 alive", []string{"t.alive.F=195", "t.alive.F=150", "t.alive.F=148"},
		[]string{cellsOf(dayOf(t, w2, 9).Cells, "t.alive.F")[0], cellsOf(dayOf(t, w2, 10).Cells, "t.alive.F")[0], cellsOf(dayOf(t, w2, 11).Cells, "t.alive.F")[0]})
	diff(t, "SAPT 1", []string{"t.base.F=200", "t.placed=220", "t.cum.F=5"}, cellsOf(weekOf(t, resp, 1).Cells, "t.base.F", "t.placed", "t.cum.F"))

	// Only Ferma A seen (its manager): the series starts with A's cycle, and
	// the birds that arrived from B count in its base.
	resp = f.mustTable(series, calc.FarmFilter{IDs: []uuid.UUID{f.a}})
	if resp.Period.SaptFrom != 2 || resp.Period.WeeksTotal != 6 {
		t.Errorf("A only: period %+v", resp.Period)
	}
	diff(t, "A only SAPT 7", []string{"t.base.F=280", "t.cum.F=3"}, cellsOf(weekOf(t, resp, 7).Cells, "t.base.F", "t.cum.F"))

	// Not found: an unknown series, a series with no cycle on the caller's farms.
	if _, err := f.table(TableQuery{View: "series", SeriesID: ptr(uuid.New())}, calc.AllFarms); !errors.Is(err, ErrSeriesNotFound) {
		t.Errorf("unknown series: %v", err)
	}
	if _, err := f.table(series, calc.FarmFilter{IDs: []uuid.UUID{uuid.New()}}); !errors.Is(err, ErrSeriesNotFound) {
		t.Errorf("no cycle on the caller's farms: %v", err)
	}
	if _, err := f.table(series, calc.FarmFilter{}); !errors.Is(err, ErrSeriesNotFound) {
		t.Errorf("zero Farms: %v", err)
	}
}

// TestViewStatements (T3 criterion 8, D6): the statements of a section,
// detail and series page.
func TestViewStatements(t *testing.T) {
	f := newTabFarms(t)
	pool, st := tracedPool(t, f.d)
	run := func(t *testing.T, q TableQuery, want ...string) {
		t.Helper()
		q.Tab = tabDoubleName
		if _, err := Build(context.Background(), pool, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms}); err != nil {
			t.Fatal(err)
		}
		if got := st.take(); !slices.Equal(got, want) {
			t.Errorf("statements %q, want %q", got, want)
		}
	}
	t.Run("section", func(t *testing.T) {
		run(t, TableQuery{View: "section", SectionID: ptr(f.sec["H1"])}, "PeriodTableSection", "CalcFarmCycles", "PeriodTableDays")
	})
	t.Run("detail, no hall emptied before the page", func(t *testing.T) {
		run(t, TableQuery{View: "farm", FarmID: &f.a, Detail: "halls", Before: intp(4)}, "CalcFarmCycles", "PeriodTableDays")
	})
	t.Run("detail, a hall emptied before the page", func(t *testing.T) {
		run(t, TableQuery{View: "farm", FarmID: &f.a, Detail: "halls"}, "CalcFarmCycles", "PeriodTableDays", "CalcEmptySince")
	})
	t.Run("series", func(t *testing.T) {
		run(t, TableQuery{View: "series", SeriesID: &f.series}, "PeriodTableSeries", "PeriodTableDays")
	})
}
