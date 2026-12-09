package periodtable

import (
	"testing"

	"github.com/google/uuid"
)

// carriedRollup adds farm C to the leaf fixture (M7-D11): hall C1 with compartment C1.1 and a parentless section
// C2. 100 ♀ placed into C1.1 on 05.10, before the cycle that starts on 10.10 with them carried in; ♀ 2 die in
// C1.1 on 11.10 and ♀ 3 on 12.10.
func (f *leafFarms) carriedRollup() (farm uuid.UUID) {
	f.t.Helper()
	C := f.id(`insert into farm (name, name_key, type) values ('Ferma C', 'ferma c', 'laying')`)
	sec := func(code string, parent *uuid.UUID, sort int) uuid.UUID {
		id := f.id(`insert into section (farm_id, code, parent_id, sort_order) values ($1, $2, $3, $4)`, C, code, parent, sort)
		f.sec[code] = id
		return id
	}
	hall := sec("C1", nil, 1)
	sec("C1.1", &hall, 1)
	sec("C2", nil, 2)

	e := f.entry("placement", C, nil, oct(5))
	f.event(e, C, "C1.1", oct(5), "F", "placement", 100, "")
	e = f.entry("daily", C, nil, oct(11))
	f.event(e, C, "C1.1", oct(11), "F", "mortality", -2, "")
	e = f.entry("daily", C, nil, oct(12))
	f.event(e, C, "C1.1", oct(12), "F", "mortality", -3, "")
	return C
}

// TestRollupOpeningBalance (M7-D11): the carried 100 ♀ are the base of the cycle at farm, hall and compartment
// scope, from the origin and from a page that starts later in the cycle; a window without an origin has no
// cycle and no opening balance.
func TestRollupOpeningBalance(t *testing.T) {
	f := newLeafFarms(t)
	C := f.carriedRollup()
	farm := LeafScope{Kind: KindFarm, ID: C}
	hall := LeafScope{Kind: KindHall, ID: f.sec["C1"], Code: "C1"}
	compartment := LeafScope{Kind: KindCompartment, ID: f.sec["C1.1"], Code: "C1.1"}
	parentless := LeafScope{Kind: KindSection, ID: f.sec["C2"], Code: "C2"}

	// The page starts at the origin: the seed holds the carried birds (alive before 10.10).
	fromOrigin := f.read(LeafQuery{Windows: []FarmWindow{{FarmID: C, Origin: oct(10), From: oct(10), To: oct(31)}}})
	for _, s := range []LeafScope{farm, hall, compartment} {
		last := on(t, Rollup(fromOrigin, s), oct(31))
		if last.Base != ps(100, 0) || last.CumDeaths != ps(5, 0) || last.AliveEnd != ps(95, 0) {
			t.Errorf("%s from the origin, 31.10: base %+v deaths %+v alive %+v; want 100·0, 5·0, 95·0",
				s.Kind, last.Base, last.CumDeaths, last.AliveEnd)
		}
		if first := on(t, Rollup(fromOrigin, s), oct(10)); first.Base != ps(100, 0) {
			t.Errorf("%s on 10.10: base %+v, want 100·0", s.Kind, first.Base)
		}
	}
	if got := on(t, Rollup(fromOrigin, parentless), oct(31)).Base; got != ps(0, 0) {
		t.Errorf("C2 (no birds): base %+v, want 0", got)
	}

	// The page starts on 12.10, two days into the cycle: the seed's counts of 10–11.10 and the carried birds.
	later := f.read(LeafQuery{Windows: []FarmWindow{{FarmID: C, Origin: oct(10), From: oct(12), To: oct(31)}}})
	for _, s := range []LeafScope{farm, hall, compartment} {
		r := on(t, Rollup(later, s), oct(12))
		if r.Base != ps(100, 0) || r.CumDeaths != ps(5, 0) {
			t.Errorf("%s from 12.10: base %+v deaths %+v; want 100·0 and 5·0", s.Kind, r.Base, r.CumDeaths)
		}
	}

	// No origin: no cycle, so no opening balance and no cumulants.
	noOrigin := f.read(LeafQuery{Windows: []FarmWindow{{FarmID: C, From: oct(12), To: oct(31)}}})
	if r := on(t, Rollup(noOrigin, farm), oct(12)); r.Base != ps(0, 0) {
		t.Errorf("no origin, 12.10: base %+v, want 0", r.Base)
	}
}
