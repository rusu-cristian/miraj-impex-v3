package periodtable

import (
	"context"
	"testing"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Păsări tab on hand-built farms (T4 criteria 1, 2).

// newPasariFarms is newTabFarms (tab_test.go) plus a sexing error on 19.10
// in H1.1 (♀ −2 · ♂ +2), so every Păsări group has a record on Ferma A.
func newPasariFarms(t *testing.T) *leafFarms {
	t.Helper()
	f := newTabFarms(t)
	e := f.entry("daily", f.a, nil, oct(19))
	f.event(e, f.a, "H1.1", oct(19), "F", "sexing_error", -2, "")
	f.event(e, f.a, "H1.1", oct(19), "M", "sexing_error", 2, "")
	return f
}

func (f *leafFarms) pasari(q TableQuery) TableResponse {
	f.t.Helper()
	q.Tab = tabPasari
	return f.mustTable(q, calc.AllFarms)
}

// TestPasariGroups (criterion 1): order (D167), chips and types (D45), the
// series view without transfer (Q7), the notes (Q2).
func TestPasariGroups(t *testing.T) {
	f := newPasariFarms(t)
	farm := TableQuery{View: "farm", FarmID: &f.a}

	resp := f.pasari(farm)
	diff(t, "groups", []string{"vii", "mortalitate", "cumPct", "sacrificare", "eroare_sexare", "transfer", "populare", "vanzare"},
		groupIDs(resp.Groups))
	var heads []string
	for _, g := range resp.Groups {
		heads = append(heads, g.Record+" "+g.Label+" "+g.Leaves[0].ID+" "+g.Leaves[0].Kind+" "+g.Leaves[1].ID)
	}
	diff(t, "heads", []string{
		"vii În viață alive.F level alive.M",
		"mortalitate Mortalitate mortality.F count mortality.M",
		"mortalitate % cumulat cumPct.F rate cumPct.M",
		"sacrificare Sacrificare cull.F count cull.M",
		"eroare_sexare Eroare sexare sexing.F count sexing.M",
		"transfer Transfer transfer.F count transfer.M",
		"populare Populare placed.F count placed.M",
		"vanzare Vânzare sold.F count sold.M",
	}, heads)
	diff(t, "notes", []string{messages.NotePasari(), messages.NoteCullsSeparate()}, resp.Notes)

	for _, c := range []struct {
		types []string
		want  []string
	}{
		{[]string{"vanzare"}, []string{"vii", "vanzare"}},
		{[]string{"mortalitate"}, []string{"vii", "mortalitate", "cumPct"}},
		{[]string{"oua", "hrana"}, []string{"vii"}},
	} {
		q := farm
		q.Types = c.types
		diff(t, "types", c.want, groupIDs(f.pasari(q).Groups))
	}

	// Ferma B (growth, closed 10.10): no cull, no sexing error, so no
	// "Sacrificările…" note.
	resp = f.pasari(TableQuery{View: "farm", FarmID: &f.b})
	diff(t, "Ferma B groups", []string{"vii", "mortalitate", "cumPct", "transfer", "populare", "vanzare"}, groupIDs(resp.Groups))
	diff(t, "Ferma B notes", []string{messages.NotePasari()}, resp.Notes)

	resp = f.pasari(TableQuery{View: "series", SeriesID: &f.series})
	diff(t, "series groups", []string{"vii", "mortalitate", "cumPct", "sacrificare", "eroare_sexare", "populare", "vanzare"},
		groupIDs(resp.Groups))
	diff(t, "series notes", []string{messages.NotePasariSeries(), messages.NoteCullsSeparate()}, resp.Notes)
}

// TestPasariCells (criterion 2): counts, signed transfers netted per scope,
// % cumulat from the scope's base, Mortalitate "missing".
func TestPasariCells(t *testing.T) {
	f := newPasariFarms(t)
	farm := TableQuery{View: "farm", FarmID: &f.a, Before: intp(4)}

	resp := f.pasari(farm)
	// SAPT 2 (10–14.10): B → A ♀ 150 · ♂ 20 into H1.1, placements H1.2 ♀ 100
	// and H3.1 ♀ 30, H1.1 ♀ 2 dead on 11.10 (the 13.10 row and the 14.10
	// entry are deleted).
	w2 := weekOf(t, resp, 2)
	diff(t, "SAPT 2", []string{"alive.F=278", "alive.M=20", "mortality.F=2", "mortality.M=0", "transfer.F=150", "transfer.M=20",
		"placed.F=130", "placed.M=0", "sold.F=0", "cumPct.F=0.7143", "cumPct.M=0"},
		cellsOf(w2.Cells, "alive.F", "alive.M", "mortality.F", "mortality.M", "transfer.F", "transfer.M",
			"placed.F", "placed.M", "sold.F", "cumPct.F", "cumPct.M"))
	// 12.10: no mortality row though the farm had birds.
	d12 := dayOf(t, w2, 12)
	diff(t, "12.10", []string{"mortality.F=null", "mortality.M=null"}, cellsOf(d12.Cells, "mortality.F", "mortality.M"))
	diff(t, "12.10 reasons", map[string]string{"mortality.F": "missing", "mortality.M": "missing"}, d12.Reasons)
	// 10.10, before the first bird arrives that day, still counts: the
	// transfer is the day's.
	diff(t, "10.10", []string{"alive.F=150", "transfer.F=150"}, cellsOf(dayOf(t, w2, 10).Cells, "alive.F", "transfer.F"))

	// SAPT 3 (15–21.10): the moves H1.1 → H1.2 ♀ 30 and H1.2 → S2 ♀ 10 net
	// to 0 on the farm; H1.2 ♀ 1 dead, H1.1 ♂ 1 culled, H3.1 sold ♀ 30,
	// sexing error ♀ −2 · ♂ +2. % cumulat: ♀ 3 ÷ 280, ♂ 1 ÷ 20.
	w3 := weekOf(t, resp, 3)
	diff(t, "SAPT 3", []string{"alive.F=245", "alive.M=21", "mortality.F=1", "mortality.M=0", "cull.F=0", "cull.M=1",
		"sexing.F=-2", "sexing.M=2", "transfer.F=0", "transfer.M=0", "placed.F=0", "sold.F=30", "cumPct.F=1.0714", "cumPct.M=5"},
		cellsOf(w3.Cells, "alive.F", "alive.M", "mortality.F", "mortality.M", "cull.F", "cull.M",
			"sexing.F", "sexing.M", "transfer.F", "transfer.M", "placed.F", "sold.F", "cumPct.F", "cumPct.M"))
	if w3.Status != nil {
		t.Errorf("SAPT 3 status %v without a guide", w3.Status)
	}
	diff(t, "totals", []string{"mortality.F=3", "cull.M=1", "transfer.F=150", "placed.F=130", "sold.F=30", "alive.F=245", "cumPct.F=1.0714"},
		cellsOf(resp.Totals.Cells, "mortality.F", "cull.M", "transfer.F", "placed.F", "sold.F", "alive.F", "cumPct.F"))

	// Halls: H1 → S2 ♀ 10 crosses the hall's edge, H1.1 → H1.2 doesn't.
	q := farm
	q.Detail = "halls"
	w3 = weekOf(t, f.pasari(q), 3)
	diff(t, "SAPT 3 halls", []string{"transfer.F@H1=-10", "transfer.F@S2=10", "cumPct.F@H1=1.2", "cumPct.F@S2=0"},
		cellsOf(w3.Cells, "transfer.F@H1", "transfer.F@S2", "cumPct.F@H1", "cumPct.F@S2"))
	// Compartments: every move is signed.
	q.Detail = "sections"
	w3 = weekOf(t, f.pasari(q), 3)
	diff(t, "SAPT 3 sections", []string{"transfer.F@H1.1=-30", "transfer.F@H1.2=20", "transfer.F@S2=10", "sexing.M@H1.1=2",
		"cumPct.F@H1.1=1.3333", "cumPct.F@H1.2=0.7692"},
		cellsOf(w3.Cells, "transfer.F@H1.1", "transfer.F@H1.2", "transfer.F@S2", "sexing.M@H1.1", "cumPct.F@H1.1", "cumPct.F@H1.2"))

	// H3 emptied by the sale of 20.10: alive and % cumulat are levels.
	q.Detail = "halls"
	w3 = weekOf(t, f.pasari(q), 3)
	diff(t, "SAPT 3 H3", []string{"alive.F@H3=null", "cumPct.F@H3=null", "sold.F@H3=30", "mortality.F@H3=null"},
		cellsOf(w3.Cells, "alive.F@H3", "cumPct.F@H3", "sold.F@H3", "mortality.F@H3"))
	for _, k := range []string{"alive.F@H3", "cumPct.F@H3", "cumPct.M@H3"} {
		if w3.Reasons[k] != "empty_since:2026-10-20" {
			t.Errorf("SAPT 3 reasons[%s] = %q", k, w3.Reasons[k])
		}
	}
	if w3.Reasons["mortality.F@H3"] != ReasonMissing {
		t.Errorf("SAPT 3 H3 mortality reason %q: it had birds and no mortality row", w3.Reasons["mortality.F@H3"])
	}

	// The series view counts each farm inside its cycle: Ferma B's placement
	// and mortality, no transfer group, the transfer B → A counted once.
	resp = f.pasari(TableQuery{View: "series", SeriesID: &f.series, Before: intp(4), FromSapt: intp(1)})
	diff(t, "series SAPT 2", []string{"placed.F=130", "transfer.F=absent", "alive.F=278"},
		cellsOf(weekOf(t, resp, 2).Cells, "placed.F", "transfer.F", "alive.F"))
	diff(t, "series totals", []string{"placed.F=330", "placed.M=20", "mortality.F=8", "cumPct.F=2.4242"},
		cellsOf(resp.Totals.Cells, "placed.F", "placed.M", "mortality.F", "cumPct.F"))
}

// TestPasariCumPctStatus (criterion 2): % cumulat ♀ against the guide's
// mortality_cum_pct of the SAPT of the row's last day; the totals take the
// newest loaded week's; ♂ has no status.
func TestPasariCumPctStatus(t *testing.T) {
	f := newFarmT(t)
	f.exec(`update guide_week set mortality_cum_pct = case week when 26 then 5 when 27 then 2.5 end
		where guide_id = $1 and sex = 'F' and week in (26, 27)`, f.guide)
	resp := f.build(TableQuery{View: "farm", FarmID: &f.farm, Tab: tabPasari})

	// SAPT 27 (17–18.11): ♀ 7 ÷ 250 = 2,8 % > 2,5; 17.11: 4 ÷ 250 = 1,6 %.
	w27 := weekOf(t, resp, 27)
	diff(t, "SAPT 27", []string{"cumPct.F=2.8", "mortality.F=4", "cull.F=1"}, cellsOf(w27.Cells, "cumPct.F", "mortality.F", "cull.F"))
	diff(t, "SAPT 27 status", map[string]string{"cumPct.F": "abatere"}, w27.Status)
	diff(t, "17.11 status", map[string]string{"cumPct.F": "in_norma"}, dayOf(t, w27, 17).Status)
	// SAPT 26: 2 ÷ 250 = 0,8 % ≤ 5. SAPT 25: no guide value, no status.
	diff(t, "SAPT 26 status", map[string]string{"cumPct.F": "in_norma"}, weekOf(t, resp, 26).Status)
	if st := weekOf(t, resp, 25).Status; st != nil {
		t.Errorf("SAPT 25 status %v: the guide has no value", st)
	}
	// The foot (SAPT 24–27) is % cumulat at 18.11, 2,8 % against SAPT 27's 2,5.
	diff(t, "totals", []string{"cumPct.F=2.8"}, cellsOf(resp.Totals.Cells, "cumPct.F"))
	diff(t, "totals status", map[string]string{"cumPct.F": "abatere"}, resp.Totals.Status)

	// One week loaded (SAPT 26): the foot is 26's, 0,8 % ≤ 5.
	sapt := 26
	one := f.build(TableQuery{View: "farm", FarmID: &f.farm, Tab: tabPasari, Sapt: &sapt})
	diff(t, "SAPT 26 foot status", map[string]string{"cumPct.F": "in_norma"}, one.Totals.Status)
}

// TestPasariLegacy (criterion 2): a past cycle without a flock count has no
// vii, Mortalitate from the register (an emptying day → null "emptying") and
// % cumulat null with "no_flock_count".
func TestPasariLegacy(t *testing.T) {
	f := newLeafFarms(t)
	sep := func(d int) timex.Day { return timex.MustDay(2026, time.September, d) }
	series := f.id(`insert into series (name, name_key, year, placement_date) values ('Seria V', 'seria v', 2032, $1)`, sep(1))
	farm := f.id(`insert into farm (name, name_key, type) values ('Ferma V', 'ferma v', 'laying')`)
	cycle := f.id(`insert into cycle (series_id, farm_id, start_date, end_date, started_by, ended_by)
		values ($1, $2, $3, $4, 'auto', 'emptied')`, series, farm, sep(1), sep(20))
	sec := f.id(`insert into section (farm_id, code, sort_order) values ($1, 'V1', 1)`, farm)
	e := f.entry("migration", farm, nil, sep(20))
	f.exec(`insert into legacy_mortality (entry_id, farm_id, section_id, date, sex, deaths, emptying)
		values ($1, $2, $3, $4, 'F', 3, false), ($1, $2, $3, $4, 'M', 1, false), ($1, $2, $3, $5, 'F', 40, true)`,
		e, farm, sec, sep(5), sep(19))

	resp, err := Build(context.Background(), f.d.App, Input{
		Query: TableQuery{View: "farm", FarmID: &farm, CycleID: &cycle, Tab: tabPasari, FromSapt: intp(1)},
		Today: testdb.Today, Now: testdb.Now(), Prices: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	diff(t, "groups", []string{"mortalitate", "cumPct"}, groupIDs(resp.Groups))
	w1 := weekOf(t, resp, 1)
	diff(t, "SAPT 1", []string{"mortality.F=3", "mortality.M=1", "cumPct.F=null", "cumPct.M=null", "alive.F=absent"},
		cellsOf(w1.Cells, "mortality.F", "mortality.M", "cumPct.F", "cumPct.M", "alive.F"))
	diff(t, "SAPT 1 reasons", map[string]string{"cumPct.F": "no_flock_count", "cumPct.M": "no_flock_count"}, w1.Reasons)
	var d19 DayRow
	for _, d := range weekOf(t, resp, 3).Days {
		if d.Date == sep(19) {
			d19 = d
		}
	}
	diff(t, "19.09", []string{"mortality.F=null", "mortality.M=null"}, cellsOf(d19.Cells, "mortality.F", "mortality.M"))
	diff(t, "19.09 reasons", map[string]string{"mortality.F": "emptying", "cumPct.F": "no_flock_count", "cumPct.M": "no_flock_count"}, d19.Reasons)
	diff(t, "totals", []string{"mortality.F=3", "mortality.M=1"}, cellsOf(resp.Totals.Cells, "mortality.F", "mortality.M"))
}
