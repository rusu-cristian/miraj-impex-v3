package calc

import (
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// carriedFarm adds farm C to the fixture (M7-D11, the opening balance): a hall C1 with compartment C1.1 and a
// parentless section C2 (never holds birds). The series placed 100 ♀ into C1.1 on 05.01, before the manual cycle
// that starts on 10.01 with them carried in. Before the cycle start, two rows that must not count: a placement
// row of ♀ 50 soft-deleted on 03.01, and a mortality ♀ 30 of 04.01 whose entry is deleted. After it, ♀ 2 die on
// 11.01 and ♀ 3 on 12.01, all in C1.1.
//
//	C1.1 ♀ 100 carried in → 95 on 12.01; the open cycle has 100 at its start and 5 deaths: 5,0 %.
func (f *fixture) carriedFarm() uuid.UUID {
	f.t.Helper()
	C := f.id(`insert into farm (name, name_key, type) values ('Ferma C', 'ferma c', 'laying')`)
	hall := f.section(C, "C1", nil, 1)
	f.section(C, "C1.1", &hall, 1)
	f.section(C, "C2", nil, 2)

	e := f.entry("placement", C, nil, jan(5))
	f.bird(e, C, "C1.1", jan(5), "F", "placement", 100, "")
	e = f.entry("placement", C, nil, jan(3))
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty, deleted_at)
		values ($1, $2, $3, $4, 'F', 'placement', 50, $5)`, e, C, f.sec["C1.1"], jan(3), testdb.Now())
	user := f.id(`insert into app_user (name, login, password_hash, role) values ('Ion', 'ion', 'x', 'owner')`)
	gone := f.id(`insert into entry (kind, farm_id, date, source, deleted_at, deleted_by)
		values ('daily', $1, $2, 'manual', $3, $4)`, C, jan(4), testdb.Now(), user)
	f.bird(gone, C, "C1.1", jan(4), "F", "mortality", -30, "")

	f.id(`insert into cycle (series_id, farm_id, start_date, started_by, start_reason)
		values ($1, $2, $3, 'manual', 'Ross 308 creștere')`, f.series, C, jan(10))

	e = f.entry("daily", C, nil, jan(11))
	f.bird(e, C, "C1.1", jan(11), "F", "mortality", -2, "")
	e = f.entry("daily", C, nil, jan(12))
	f.bird(e, C, "C1.1", jan(12), "F", "mortality", -3, "")
	return C
}

// TestOpeningBalance (M7-D11): the birds alive at the end of the day before a cycle's start are its §5.5 base, at
// farm scope (FarmBase), at scope (ScopeBase) and in the cumulative mortality, on a farm that carried 100 ♀ in.
func TestOpeningBalance(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	C := f.carriedFarm()
	hall, compartment, parentless := f.sec["C1"], f.sec["C1.1"], f.sec["C2"]

	base, err := FarmBase(ctx, f.d.App, C, jan(10), jan(12))
	if err != nil {
		t.Fatal(err)
	}
	if want := (PerSex[int]{100, 0}); base != want {
		t.Errorf("farm base = %+v, want %+v (the carried birds, not the deleted rows)", base, want)
	}
	deaths, err := CycleDeaths(ctx, f.d.App, C, jan(10), jan(12))
	if err != nil {
		t.Fatal(err)
	}
	if want := (PerSex[int]{5, 0}); deaths != want {
		t.Errorf("deaths = %+v, want %+v (the 30 of the deleted entry are not deaths)", deaths, want)
	}
	if got := rounded(t, CumMortalityPct(deaths.F, base.F), 2); got != "5" {
		t.Errorf("♀ cum. mortality = %s %%, want 5 %%", got)
	}

	for _, tc := range []struct {
		name string
		s    Scope
		want PerSex[int]
	}{
		{"farm", Scope{FarmID: C}, PerSex[int]{100, 0}},
		{"hall", Scope{FarmID: C, SectionID: &hall}, PerSex[int]{100, 0}},
		{"compartment", Scope{FarmID: C, SectionID: &compartment}, PerSex[int]{100, 0}},
		// Nothing was ever held in C2: its base is 0, the opening included.
		{"section without birds", Scope{FarmID: C, SectionID: &parentless}, PerSex[int]{0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ScopeBase(ctx, f.d.App, tc.s, jan(10), jan(12))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("scope base = %+v, want %+v", got, tc.want)
			}
		})
	}
	// The scope readers agree with FarmBase at farm scope, and the hall's deaths are the farm's.
	scopeDeaths, err := ScopeRemovals(ctx, f.d.App, Scope{FarmID: C, SectionID: &hall}, jan(10), jan(12))
	if err != nil {
		t.Fatal(err)
	}
	if scopeDeaths.Deaths != deaths {
		t.Errorf("hall deaths = %+v, want the farm's %+v", scopeDeaths.Deaths, deaths)
	}
	farmBase, err := ScopeBase(ctx, f.d.App, Scope{FarmID: C}, jan(10), jan(12))
	if err != nil {
		t.Fatal(err)
	}
	if farmBase != base {
		t.Errorf("farm scope base %+v != FarmBase %+v", farmBase, base)
	}

	// A range starting after the carried birds' cycle start keeps the opening: the birds alive at the end of 10.01.
	if got, err := FarmBase(ctx, f.d.App, C, jan(11), jan(12)); err != nil || got != (PerSex[int]{100, 0}) {
		t.Errorf("base from 11.01 = %+v, %v; want ♀ 100", got, err)
	}
	// Control: a farm that opened empty (farm A, cycle from 10.01, nothing before it) has no opening balance: its
	// base from 05.01 is only what arrived in the range.
	if got, err := FarmBase(ctx, f.d.App, f.farmA, jan(5), jan(13)); err != nil || got != (PerSex[int]{100, 10}) {
		t.Errorf("farm A base from 05.01 = %+v, %v; want ♀ 100 · ♂ 10", got, err)
	}
	if got, err := FarmBase(ctx, f.d.App, f.farmA, jan(10), jan(13)); err != nil || got != (PerSex[int]{100, 10}) {
		t.Errorf("farm A base from 10.01 = %+v, %v; want ♀ 100 · ♂ 10 (no opening)", got, err)
	}
}
