package periodtable

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// leafFarms is a hand-built pair of farms for the leaf query and its scopes
// (plan T2 criterion 3). Dates are October 2026.
//
//	Farm B: section B1 (no parent, no children).
//	Farm A: hall H1 (H1.1, H1.2), section S2 (no parent, no children), hall H3 (H3.1).
//	01.10 placement B1 ♀ 200 ♂ 20.        05.10 mortality B1 ♀ 5.
//	10.10 transfer B → A: B1 → H1.1 ♀ 150 ♂ 20; sale B1 ♀ 45 (B is empty).
//	11.10 mortality H1.1 ♀ 2.             12.10 placement H1.2 ♀ 100, H3.1 ♀ 30.
//	13.10 mortality H1.1 ♀ 7, the row soft-deleted.
//	14.10 mortality H1.2 ♀ 9, its entry deleted.
//	15.10 move H1.1 → H1.2 ♀ 30 (inside H1).  16.10 move H1.2 → S2 ♀ 10 (across halls).
//	17.10 mortality H1.2 ♀ 1.              18.10 cull H1.1 ♂ 1.
//	20.10 sale H3.1 ♀ 30 (H3 is empty from 20.10); eggs H1 100 (cat 1 + 1 + 1, inc. 97,
//	      jos 2, 60 g); feed H1.1 ♀ 100 g (11,8 kg), S2 ♀ 100 g with a register kg of
//	      2,0 (20 register birds); weighing H1.1 ♀ 2 000 g, CV 8, unif. 80, sample 50.
//	21.10 an egg row on S2 soft-deleted; legacy mortality S2 ♀ 3.
//	22.10 legacy emptying H1.2 ♀ 5.
//
// On 31.10: H1.1 ♀ 118 ♂ 19, H1.2 ♀ 119, S2 ♀ 10, H3.1 0. Farm A base ♀ 280
// (150 arrived + 130 placed) ♂ 20, deaths ♀ 3 ♂ 1.
type leafFarms struct {
	t        *testing.T
	d        *testdb.DB
	a, b     uuid.UUID
	series   uuid.UUID
	sec      map[string]uuid.UUID
	feedType uuid.UUID
}

func oct(d int) timex.Day { return day(time.October, d) }

func newLeafFarms(t *testing.T) *leafFarms {
	t.Helper()
	f := &leafFarms{t: t, d: testdb.New(t), sec: map[string]uuid.UUID{}}
	f.series = f.id(`insert into series (name, name_key, year, placement_date) values ('Seria L', 'seria l', 2031, $1)`, oct(1))
	f.b = f.id(`insert into farm (name, name_key, type) values ('Ferma B', 'ferma b', 'growth')`)
	f.a = f.id(`insert into farm (name, name_key, type) values ('Ferma A', 'ferma a', 'laying')`)
	sec := func(farm uuid.UUID, code string, parent *uuid.UUID, sort int) uuid.UUID {
		id := f.id(`insert into section (farm_id, code, parent_id, sort_order) values ($1, $2, $3, $4)`, farm, code, parent, sort)
		f.sec[code] = id
		return id
	}
	sec(f.b, "B1", nil, 1)
	h1 := sec(f.a, "H1", nil, 1)
	sec(f.a, "H1.1", &h1, 1)
	sec(f.a, "H1.2", &h1, 2)
	sec(f.a, "S2", nil, 2)
	h3 := sec(f.a, "H3", nil, 3)
	sec(f.a, "H3.1", &h3, 1)

	e := f.entry("placement", f.b, nil, oct(1))
	f.event(e, f.b, "B1", oct(1), "F", "placement", 200, "")
	f.event(e, f.b, "B1", oct(1), "M", "placement", 20, "")
	e = f.entry("daily", f.b, nil, oct(5))
	f.event(e, f.b, "B1", oct(5), "F", "mortality", -5, "")
	e = f.entry("transfer", f.b, &f.a, oct(10))
	for _, x := range []struct {
		sex string
		qty int
	}{{"F", 150}, {"M", 20}} {
		f.event(e, f.b, "B1", oct(10), x.sex, "transfer", -x.qty, "H1.1")
		f.event(e, f.a, "H1.1", oct(10), x.sex, "transfer", x.qty, "B1")
	}
	e = f.entry("sale", f.b, nil, oct(10))
	f.event(e, f.b, "B1", oct(10), "F", "sale", -45, "")

	e = f.entry("daily", f.a, nil, oct(11))
	f.event(e, f.a, "H1.1", oct(11), "F", "mortality", -2, "")
	e = f.entry("placement", f.a, nil, oct(12))
	f.event(e, f.a, "H1.2", oct(12), "F", "placement", 100, "")
	f.event(e, f.a, "H3.1", oct(12), "F", "placement", 30, "")
	e = f.entry("daily", f.a, nil, oct(13))
	dead := f.event(e, f.a, "H1.1", oct(13), "F", "mortality", -7, "")
	f.exec(`update bird_event set deleted_at = now() where id = $1`, dead)
	e = f.entry("daily", f.a, nil, oct(14))
	f.event(e, f.a, "H1.2", oct(14), "F", "mortality", -9, "")
	owner := f.id(`insert into app_user (name, login, password_hash, role) values ('Ion L', 'ion.l', 'x', 'owner')`)
	f.exec(`update entry set deleted_at = now(), deleted_by = $2 where id = $1`, e, owner)
	e = f.entry("transfer", f.a, &f.a, oct(15))
	f.event(e, f.a, "H1.1", oct(15), "F", "transfer", -30, "H1.2")
	f.event(e, f.a, "H1.2", oct(15), "F", "transfer", 30, "H1.1")
	e = f.entry("transfer", f.a, &f.a, oct(16))
	f.event(e, f.a, "H1.2", oct(16), "F", "transfer", -10, "S2")
	f.event(e, f.a, "S2", oct(16), "F", "transfer", 10, "H1.2")
	e = f.entry("daily", f.a, nil, oct(17))
	f.event(e, f.a, "H1.2", oct(17), "F", "mortality", -1, "")
	e = f.entry("daily", f.a, nil, oct(18))
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty, cull_reason)
		values ($1, $2, $3, $4, 'M', 'cull', -1, 'boala')`, e, f.a, f.sec["H1.1"], oct(18))
	e = f.entry("sale", f.a, nil, oct(20))
	f.event(e, f.a, "H3.1", oct(20), "F", "sale", -30, "")

	e = f.entry("daily", f.a, nil, oct(20))
	f.exec(`insert into egg_production (entry_id, farm_id, section_id, date, floor_eggs, cat1, cat2, cat3, hatching_eggs, avg_egg_weight_g)
		values ($1, $2, $3, $4, 2, 1, 1, 1, 97, 60)`, e, f.a, f.sec["H1"], oct(20))
	e = f.entry("daily", f.a, nil, oct(21))
	f.exec(`insert into egg_production (entry_id, farm_id, section_id, date, cat1, cat2, cat3, hatching_eggs, deleted_at)
		values ($1, $2, $3, $4, 1, 1, 1, 500, now())`, e, f.a, f.sec["S2"], oct(21))

	f.feedType = f.id(`insert into feed_type (name, name_key) values ('Breeder L', 'breeder l')`)
	e = f.entry("feed_daily", f.a, nil, oct(20))
	f.exec(`insert into feed_allocation (entry_id, farm_id, section_id, date, sex, feed_type_id, g_per_bird, kg_recorded)
		values ($1, $2, $3, $5, 'F', $6, 100, null), ($1, $2, $4, $5, 'F', $6, 100, 2.0)`,
		e, f.a, f.sec["H1.1"], f.sec["S2"], oct(20), f.feedType)
	e = f.entry("weighing", f.a, nil, oct(20))
	f.exec(`insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g, cv_pct, uniformity_pct, sample_size)
		values ($1, $2, $3, $4, 'F', 2000, 8, 80, 50)`, e, f.a, f.sec["H1.1"], oct(20))
	e = f.entry("migration", f.a, nil, oct(21))
	f.exec(`insert into legacy_mortality (entry_id, farm_id, section_id, date, sex, deaths, emptying)
		values ($1, $2, $3, $5, 'F', 3, false), ($1, $2, $4, $6, 'F', 5, true)`,
		e, f.a, f.sec["S2"], f.sec["H1.2"], oct(21), oct(22))
	return f
}

func (f *leafFarms) id(sql string, args ...any) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.d.App.QueryRow(context.Background(), sql+" returning id", args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *leafFarms) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.App.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *leafFarms) entry(kind string, farm uuid.UUID, peer *uuid.UUID, on timex.Day) uuid.UUID {
	f.t.Helper()
	var series *uuid.UUID
	if kind == "placement" {
		series = &f.series
	}
	return f.id(`insert into entry (kind, farm_id, peer_farm_id, date, series_id) values ($1, $2, $3, $4, $5)`,
		kind, farm, peer, on, series)
}

// event inserts a bird event; peer is the peer section's code ("" = none).
func (f *leafFarms) event(entry, farm uuid.UUID, code string, on timex.Day, sex, typ string, qty int, peer string) uuid.UUID {
	f.t.Helper()
	var peerID *uuid.UUID
	if peer != "" {
		p := f.sec[peer]
		peerID = &p
	}
	return f.id(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty, peer_section_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`, entry, farm, f.sec[code], on, sex, typ, qty, peerID)
}

func (f *leafFarms) read(q LeafQuery) LeafDays {
	f.t.Helper()
	d, err := ReadLeafDays(context.Background(), f.d.App, q)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

// farmA is farm A over 10.10–31.10, the cycle from 10.10.
func (f *leafFarms) farmA() LeafDays {
	return f.read(LeafQuery{Windows: []FarmWindow{{FarmID: f.a, From: oct(10), To: oct(31)}}})
}

func ps(f, m int) calc.PerSex[int] { return calc.PerSex[int]{F: f, M: m} }

// on returns the day of rows dated d.
func on(t *testing.T, rows []ScopeDay, d timex.Day) ScopeDay {
	t.Helper()
	for _, r := range rows {
		if r.Date == d {
			return r
		}
	}
	t.Fatalf("no row on %s", d)
	return ScopeDay{}
}

// birds is one line per day of the bird figures a test reads.
func birds(r ScopeDay) string {
	return fmt.Sprintf("%s alive %d·%d→%d·%d in %d·%d out %d·%d base %d·%d deaths %d·%d",
		r.Date, r.AliveStart.F, r.AliveStart.M, r.AliveEnd.F, r.AliveEnd.M,
		r.TransferIn.F, r.TransferIn.M, r.TransferOut.F, r.TransferOut.M,
		r.Base.F, r.Base.M, r.CumDeaths.F, r.CumDeaths.M)
}

func birdLines(rows []ScopeDay, days ...int) []string {
	out := []string{}
	for _, r := range rows {
		for _, d := range days {
			if r.Date == oct(d) {
				out = append(out, birds(r))
			}
		}
	}
	return out
}

// TestRollupInternalMoves: a move inside H1 nets to 0 at farm and hall
// scope and shows signed at compartment scope; a move from H1 to S2 nets to
// 0 at farm scope and crosses the hall's edge.
func TestRollupInternalMoves(t *testing.T) {
	f := newLeafFarms(t)
	d := f.farmA()
	scopes := map[string]LeafScope{
		"farm": {Kind: KindFarm, ID: f.a},
		"H1":   {Kind: KindHall, ID: f.sec["H1"], Code: "H1"},
		"H1.1": {Kind: KindCompartment, ID: f.sec["H1.1"], Code: "H1.1"},
		"H1.2": {Kind: KindCompartment, ID: f.sec["H1.2"], Code: "H1.2"},
		"S2":   {Kind: KindSection, ID: f.sec["S2"], Code: "S2"},
	}
	want := map[string][]string{
		"farm": {
			"2026-10-10 alive 0·0→150·20 in 150·20 out 0·0 base 150·20 deaths 0·0",
			"2026-10-15 alive 278·20→278·20 in 0·0 out 0·0 base 280·20 deaths 2·0",
			"2026-10-16 alive 278·20→278·20 in 0·0 out 0·0 base 280·20 deaths 2·0",
			"2026-10-31 alive 247·19→247·19 in 0·0 out 0·0 base 280·20 deaths 3·1",
		},
		"H1": {
			"2026-10-10 alive 0·0→150·20 in 150·20 out 0·0 base 150·20 deaths 0·0",
			"2026-10-15 alive 248·20→248·20 in 0·0 out 0·0 base 250·20 deaths 2·0",
			"2026-10-16 alive 248·20→238·20 in 0·0 out 10·0 base 250·20 deaths 2·0",
			"2026-10-31 alive 237·19→237·19 in 0·0 out 0·0 base 250·20 deaths 3·1",
		},
		"H1.1": {
			"2026-10-10 alive 0·0→150·20 in 150·20 out 0·0 base 150·20 deaths 0·0",
			"2026-10-15 alive 148·20→118·20 in 0·0 out 30·0 base 150·20 deaths 2·0",
			"2026-10-16 alive 118·20→118·20 in 0·0 out 0·0 base 150·20 deaths 2·0",
			"2026-10-31 alive 118·19→118·19 in 0·0 out 0·0 base 150·20 deaths 2·1",
		},
		"H1.2": {
			"2026-10-10 alive 0·0→0·0 in 0·0 out 0·0 base 0·0 deaths 0·0",
			"2026-10-15 alive 100·0→130·0 in 30·0 out 0·0 base 130·0 deaths 0·0",
			"2026-10-16 alive 130·0→120·0 in 0·0 out 10·0 base 130·0 deaths 0·0",
			"2026-10-31 alive 119·0→119·0 in 0·0 out 0·0 base 130·0 deaths 1·0",
		},
		"S2": {
			"2026-10-10 alive 0·0→0·0 in 0·0 out 0·0 base 0·0 deaths 0·0",
			"2026-10-15 alive 0·0→0·0 in 0·0 out 0·0 base 0·0 deaths 0·0",
			"2026-10-16 alive 0·0→10·0 in 10·0 out 0·0 base 10·0 deaths 0·0",
			"2026-10-31 alive 10·0→10·0 in 0·0 out 0·0 base 10·0 deaths 0·0",
		},
	}
	for name, s := range scopes {
		rows := Rollup(d, s)
		if len(rows) != 22 {
			t.Fatalf("%s: %d days, want 22 (10.10–31.10)", name, len(rows))
		}
		diff(t, name, want[name], birdLines(rows, 10, 15, 16, 31))
		for _, r := range rows {
			if r.ScopeID != s.ID || r.Code != s.Code {
				t.Fatalf("%s: row of scope %s %q", name, r.ScopeID, r.Code)
			}
		}
	}
}

// TestRollupBase: the § 5.5 base per scope adds what entered from outside
// it: a placement, an arrival from another farm, a move into a compartment;
// the deleted rows (a soft-deleted mortality, a deleted entry's) are not
// deaths, and alive = base − deaths − sold − moved out on every scope.
func TestRollupBase(t *testing.T) {
	f := newLeafFarms(t)
	d := f.farmA()
	for _, c := range []struct {
		s                   LeafScope
		base, deaths, alive calc.PerSex[int]
	}{
		{LeafScope{Kind: KindFarm, ID: f.a}, ps(280, 20), ps(3, 1), ps(247, 19)},
		{LeafScope{Kind: KindHall, ID: f.sec["H1"]}, ps(250, 20), ps(3, 1), ps(237, 19)},
		{LeafScope{Kind: KindCompartment, ID: f.sec["H1.1"]}, ps(150, 20), ps(2, 1), ps(118, 19)},
		{LeafScope{Kind: KindCompartment, ID: f.sec["H1.2"]}, ps(130, 0), ps(1, 0), ps(119, 0)},
		{LeafScope{Kind: KindSection, ID: f.sec["S2"]}, ps(10, 0), ps(0, 0), ps(10, 0)},
		{LeafScope{Kind: KindHall, ID: f.sec["H3"]}, ps(30, 0), ps(0, 0), ps(0, 0)},
	} {
		last := on(t, Rollup(d, c.s), oct(31))
		if last.Base != c.base || last.CumDeaths != c.deaths || last.AliveEnd != c.alive {
			t.Errorf("%s %s on 31.10: base %+v deaths %+v alive %+v; want %+v %+v %+v",
				c.s.Kind, c.s.ID, last.Base, last.CumDeaths, last.AliveEnd, c.base, c.deaths, c.alive)
		}
	}
	// The deleted rows of 13.10 and 14.10 are not there.
	farm := Rollup(d, LeafScope{Kind: KindFarm, ID: f.a})
	for _, day := range []int{13, 14} {
		if r := on(t, farm, oct(day)); r.Mortality != ps(0, 0) || r.MortalityRows != 0 {
			t.Errorf("%s: mortality %+v rows %d, want none (deleted)", r.Date, r.Mortality, r.MortalityRows)
		}
	}
	// A scope without a leaf in the rows has no days.
	if got := Rollup(d, LeafScope{Kind: KindHall, ID: f.sec["B1"]}); len(got) != 0 {
		t.Errorf("a hall of another farm: %d days", len(got))
	}
}

// TestRollupEmptiedHall: H3 is empty from 20.10 (its compartment too);
// EmptiedBefore carries an emptying before the window.
func TestRollupEmptiedHall(t *testing.T) {
	f := newLeafFarms(t)
	d := f.farmA()
	for _, s := range []LeafScope{{Kind: KindHall, ID: f.sec["H3"]}, {Kind: KindCompartment, ID: f.sec["H3.1"]}} {
		var got []string
		for _, r := range Rollup(d, s) {
			if r.EmptySince != nil {
				got = append(got, r.Date.String()+" "+r.EmptySince.String())
			}
		}
		if len(got) != 12 || got[0] != "2026-10-20 2026-10-20" || got[11] != "2026-10-31 2026-10-20" {
			t.Errorf("%s empty since: %v, want 20.10 on 20.10–31.10", s.Kind, got)
		}
	}
	// The farm and a hall with birds are never empty.
	for _, r := range Rollup(d, LeafScope{Kind: KindFarm, ID: f.a}) {
		if r.EmptySince != nil {
			t.Fatalf("farm empty since %s on %s", r.EmptySince, r.Date)
		}
	}
	// H1.2 and S2 before their first birds were never emptied.
	if r := on(t, Rollup(d, LeafScope{Kind: KindSection, ID: f.sec["S2"]}), oct(10)); r.EmptySince != nil {
		t.Errorf("S2 on 10.10 empty since %s, want nil (never had birds)", r.EmptySince)
	}

	late := f.read(LeafQuery{Windows: []FarmWindow{{FarmID: f.a, From: oct(22), To: oct(31)}}})
	emptied := oct(20)
	for _, c := range []struct {
		before *timex.Day
		want   string
	}{{nil, "<nil>"}, {&emptied, "2026-10-20"}} {
		rows := Rollup(late, LeafScope{Kind: KindHall, ID: f.sec["H3"], EmptiedBefore: c.before})
		for _, r := range rows {
			got := "<nil>"
			if r.EmptySince != nil {
				got = r.EmptySince.String()
			}
			if got != c.want {
				t.Fatalf("H3 from 22.10 with EmptiedBefore %v: %s empty since %s, want %s", c.before, r.Date, got, c.want)
			}
		}
	}
}

// TestRollupSeries: the series of B (01.10–10.10) and A (10.10–31.10)
// counts the B → A transfer of 10.10 once: no move across the series' edge,
// alive is continuous across 10.10, and the base is the placements only.
func TestRollupSeries(t *testing.T) {
	f := newLeafFarms(t)
	d := f.read(LeafQuery{Windows: []FarmWindow{
		{FarmID: f.b, From: oct(1), To: oct(10)},
		{FarmID: f.a, From: oct(10), To: oct(31)},
	}})
	s := LeafScope{Kind: KindSeries, ID: f.series}
	rows := Rollup(d, s)
	if len(rows) != 31 {
		t.Fatalf("series: %d days, want 31 (01.10–31.10)", len(rows))
	}
	diff(t, "series", []string{
		"2026-10-01 alive 0·0→200·20 in 0·0 out 0·0 base 200·20 deaths 0·0",
		"2026-10-10 alive 195·20→150·20 in 0·0 out 0·0 base 200·20 deaths 5·0",
		"2026-10-31 alive 247·19→247·19 in 0·0 out 0·0 base 330·20 deaths 8·1",
	}, birdLines(rows, 1, 10, 31))
	for i := 1; i < len(rows); i++ {
		if rows[i].AliveStart != rows[i-1].AliveEnd {
			t.Errorf("series alive breaks on %s: start %+v after end %+v", rows[i].Date, rows[i].AliveStart, rows[i-1].AliveEnd)
		}
	}
	if r := on(t, rows, oct(10)); r.Sold != ps(45, 0) {
		t.Errorf("series 10.10 sold %+v, want 45 ♀", r.Sold)
	}

	// The same series on a page of 16.10–31.10: B's window is empty, its
	// cycle still counts in the cumulants.
	page := f.read(LeafQuery{Windows: []FarmWindow{
		{FarmID: f.b, Origin: oct(1), From: oct(16), To: oct(10)},
		{FarmID: f.a, Origin: oct(10), From: oct(16), To: oct(31)},
	}})
	clipped := Rollup(page, s)
	if len(clipped) != 16 {
		t.Fatalf("clipped series: %d days, want 16", len(clipped))
	}
	diff(t, "clipped series", []string{
		"2026-10-31 alive 247·19→247·19 in 0·0 out 0·0 base 330·20 deaths 8·1",
	}, birdLines(clipped, 31))
}

// TestRollupWindowClip: a window from 16.10 with its origin at 10.10 has
// rows from 16.10 only, and the cumulants of 10–15.10 in the seed; without
// an origin there are none.
func TestRollupWindowClip(t *testing.T) {
	f := newLeafFarms(t)
	farm := LeafScope{Kind: KindFarm, ID: f.a}
	full := Rollup(f.farmA(), farm)
	clip := Rollup(f.read(LeafQuery{Windows: []FarmWindow{{FarmID: f.a, Origin: oct(10), From: oct(16), To: oct(31)}}}), farm)
	if len(clip) != 16 || clip[0].Date != oct(16) {
		t.Fatalf("clipped: %d days from %s, want 16 from 16.10", len(clip), clip[0].Date)
	}
	for _, r := range clip {
		if want := on(t, full, r.Date); birds(r) != birds(want) {
			t.Errorf("clipped %s\n full    %s", birds(r), birds(want))
		}
	}
	none := Rollup(f.read(LeafQuery{Windows: []FarmWindow{{FarmID: f.a, From: oct(16), To: oct(31)}}}), farm)
	if last := none[len(none)-1]; last.Base != ps(0, 0) || last.CumDeaths != ps(1, 1) {
		t.Errorf("no origin: base %+v deaths %+v, want 0 and 16–31.10's ♀ 1 ♂ 1", last.Base, last.CumDeaths)
	}
}

// TestRollupUnitsFeedWeighing: eggs and hens come from the egg unit (a
// compartment takes its hall's); feed, weighing and legacy figures from
// the leaves.
func TestRollupUnitsFeedWeighing(t *testing.T) {
	f := newLeafFarms(t)
	d := f.farmA()
	type fig struct {
		Eggs, EggRows, Hatching, Floor, HensStart, HenDays int
		Kg, Fed, Register                                  string
		WGrams                                             string
		WBirds, WRows                                      int
		CV, Unif                                           string
		Sample, SampleBirds                                int
	}
	of := func(r ScopeDay) fig {
		return fig{r.Eggs, r.EggRows, r.Hatching, r.Floor, r.HensStart, r.HenDays,
			r.FeedKg.F.String(), fmt.Sprint(r.FedBirdDays.F), r.RegisterBirds.F.String(),
			r.WeightGrams.F.String(), r.WeighedBirds.F, r.Weighings.F,
			r.WeighCV.F.String() + "/" + fmt.Sprint(r.WeighCVBirds.F), r.WeighUnif.F.String() + "/" + fmt.Sprint(r.WeighUnifBirds.F),
			r.WeighSample.F, r.WeighSampleBirds.F}
	}
	for _, c := range []struct {
		s    LeafScope
		want fig
	}{
		{LeafScope{Kind: KindFarm, ID: f.a}, fig{100, 1, 97, 2, 277, 267, "13.8", "128", "138", "236000", 118, 1, "944/118", "9440/118", 50, 118}},
		{LeafScope{Kind: KindHall, ID: f.sec["H1"]}, fig{100, 1, 97, 2, 237, 237, "11.8", "118", "118", "236000", 118, 1, "944/118", "9440/118", 50, 118}},
		{LeafScope{Kind: KindCompartment, ID: f.sec["H1.2"]}, fig{100, 1, 97, 2, 237, 237, "0", "0", "0", "0", 0, 0, "0/0", "0/0", 0, 0}},
		{LeafScope{Kind: KindSection, ID: f.sec["S2"]}, fig{0, 0, 0, 0, 10, 0, "2", "10", "20", "0", 0, 0, "0/0", "0/0", 0, 0}},
	} {
		diff(t, string(c.s.Kind)+" 20.10", c.want, of(on(t, Rollup(d, c.s), oct(20))))
	}
	// H3 is emptied on 20.10 with no egg row: its 30 hens count (M2 Q1).
	if r := on(t, Rollup(d, LeafScope{Kind: KindHall, ID: f.sec["H3"]}), oct(20)); r.HensStart != 30 || r.HenDays != 30 {
		t.Errorf("H3 20.10 hens %d hen-days %d, want 30 and 30", r.HensStart, r.HenDays)
	}
	// The soft-deleted egg row of 21.10 is not there; legacy rows are.
	farm := Rollup(d, LeafScope{Kind: KindFarm, ID: f.a})
	if r := on(t, farm, oct(21)); r.Eggs != 0 || r.EggRows != 0 || r.LegacyDeaths != ps(3, 0) || r.LegacyRows != ps(1, 0) {
		t.Errorf("21.10 eggs %d rows %d legacy %+v %+v", r.Eggs, r.EggRows, r.LegacyDeaths, r.LegacyRows)
	}
	if r := on(t, farm, oct(22)); r.LegacyDeaths != ps(0, 0) || r.EmptyingRows != ps(1, 0) {
		t.Errorf("22.10 legacy %+v emptying %+v, want an emptying row only", r.LegacyDeaths, r.EmptyingRows)
	}
}
