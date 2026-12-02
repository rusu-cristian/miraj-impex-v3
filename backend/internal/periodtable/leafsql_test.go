package periodtable

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// TestLeafColumnsMapped: every figure column of the statement has a field
// in leafSQLRow and every field a column (RowToStructByName needs both).
func TestLeafColumnsMapped(t *testing.T) {
	tags := map[string]bool{}
	rt := reflect.TypeFor[leafSQLRow]()
	for i := range rt.NumField() {
		tags[rt.Field(i).Tag.Get("db")] = true
	}
	cols := append([]string{"level", "farm_ord", "farm_id", "section_id", "unit_id", "code", "tree_order", "date", "farm_type", "chips"},
		append(leafColumns(), unitFigures...)...)
	for _, c := range cols {
		if !tags[c] {
			t.Errorf("column %s has no leafSQLRow field", c)
		}
		delete(tags, c)
	}
	if len(tags) != 0 {
		t.Errorf("leafSQLRow fields without a column: %v", tags)
	}
}

// TestReadLeafDaysShape: one row per leaf × day and per unit × day of the
// window, every day present; units by code; a seed per leaf; the farm's
// type; one statement.
func TestReadLeafDaysShape(t *testing.T) {
	f := newLeafFarms(t)
	pool, st := tracedPool(t, f.d)
	d, err := ReadLeafDays(context.Background(), pool, LeafQuery{Windows: []FarmWindow{{FarmID: f.a, From: oct(10), To: oct(31)}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := st.take(); !slices.Equal(got, []string{"PeriodTableDays"}) {
		t.Errorf("statements %q, want one PeriodTableDays", got)
	}
	if len(d.Farms) != 1 || d.Farms[0].FarmID != f.a || d.Farms[0].FarmType != "laying" || d.Farms[0].From != oct(10) {
		t.Errorf("farms %+v", d.Farms)
	}
	if d.Chips == nil || len(d.Chips) != 0 {
		t.Errorf("chips without WithChips = %v, want []", d.Chips)
	}
	perLeaf := map[string][]timex.Day{}
	for _, r := range d.Leaves {
		perLeaf[r.Code] = append(perLeaf[r.Code], r.Date)
		if r.FarmID != f.a || r.SectionID != f.sec[r.Code] {
			t.Fatalf("leaf row %s: farm %s section %s", r.Code, r.FarmID, r.SectionID)
		}
	}
	units := map[string]int{}
	var unitOrder []string
	for _, u := range d.Units {
		if units[u.Code] == 0 {
			unitOrder = append(unitOrder, u.Code)
		}
		units[u.Code]++
	}
	if len(d.Leaves) != 4*22 || len(perLeaf) != 4 || len(d.Units) != 3*22 {
		t.Fatalf("%d leaf rows over %d leaves, %d unit rows; want 88 over 4, 66", len(d.Leaves), len(perLeaf), len(d.Units))
	}
	for code, days := range perLeaf {
		if len(days) != 22 || days[0] != oct(10) || days[21] != oct(31) {
			t.Errorf("%s: %d days %s–%s, want every day 10.10–31.10", code, len(days), days[0], days[len(days)-1])
		}
	}
	diff(t, "unit order", []string{"H1", "H3", "S2"}, unitOrder)
	// Leaves carry their unit and tree order: H1.1, H1.2 under H1, then S2, then H3.1 under H3.
	tree := map[string]string{}
	for _, r := range d.Leaves {
		tree[r.Code] = itoa(r.TreeOrder)
		if want := map[string]string{"H1.1": "H1", "H1.2": "H1", "S2": "S2", "H3.1": "H3"}[r.Code]; r.UnitID != f.sec[want] {
			t.Fatalf("%s unit %s, want %s", r.Code, r.UnitID, want)
		}
	}
	diff(t, "tree order", map[string]string{"H1.1": "2", "H1.2": "3", "S2": "4", "H3.1": "6"}, tree)
	// The origin defaults to From: the seeds are there, all zero.
	if len(d.Seeds) != 4 {
		t.Fatalf("%d seeds, want 4", len(d.Seeds))
	}
	for _, s := range d.Seeds {
		if s.Placed != ps(0, 0) || s.TransferIn != ps(0, 0) || s.Mortality != ps(0, 0) || !s.Date.IsZero() {
			t.Errorf("seed %s = %+v, want zeros", s.Code, s)
		}
	}
	// A day with nothing in it is a row of zeros.
	for _, r := range d.Leaves {
		if r.Code == "S2" && r.Date == oct(10) && (r.AliveEnd != ps(0, 0) || !r.FeedKg.F.IsZero() || r.FeedRows != 0) {
			t.Errorf("S2 10.10 = %+v, want zeros", r)
		}
	}
}

// TestReadLeafDaysSeeds: the seed of a window from 16.10 with its origin at
// 10.10 holds each leaf's counts of 10–15.10, transfers by edge.
func TestReadLeafDaysSeeds(t *testing.T) {
	f := newLeafFarms(t)
	d := f.read(LeafQuery{Windows: []FarmWindow{{FarmID: f.a, Origin: oct(10), From: oct(16), To: oct(31)}}})
	got := map[string][]any{}
	for _, s := range d.Seeds {
		got[s.Code] = []any{s.Placed, s.Mortality, s.TransferIn, s.TransferOut, s.TransferInXHall, s.TransferOutXHall, s.TransferInXSet, s.TransferOutXSet}
	}
	z := ps(0, 0)
	diff(t, "seeds", map[string][]any{
		// The arrival from B crosses every edge; the 15.10 move stays in H1.
		"H1.1": {z, ps(2, 0), ps(150, 20), ps(30, 0), ps(150, 20), z, ps(150, 20), z},
		// The deleted entry's mortality of 14.10 is not there.
		"H1.2": {ps(100, 0), z, ps(30, 0), z, z, z, z, z},
		"S2":   {z, z, z, z, z, z, z, z},
		"H3.1": {ps(30, 0), z, z, z, z, z, z, z},
	}, got)
	if d.Leaves[0].Date != oct(16) {
		t.Errorf("first leaf row %s, want 16.10", d.Leaves[0].Date)
	}
}

// TestReadLeafDaysPeerless: a transfer row without a peer section takes the
// other farm of its transfer entry (the source for an arrival, the
// destination for a departure) and is outside the leaf's hall.
func TestReadLeafDaysPeerless(t *testing.T) {
	f := newLeafFarms(t)
	e := f.entry("transfer", f.a, &f.a, oct(25))
	f.event(e, f.a, "H1.1", oct(25), "F", "transfer", -5, "")
	f.event(e, f.a, "S2", oct(25), "F", "transfer", 5, "")
	e = f.entry("transfer", f.b, &f.a, oct(26))
	f.event(e, f.a, "H1.2", oct(26), "F", "transfer", 3, "")
	e = f.entry("transfer", f.a, &f.b, oct(27))
	f.event(e, f.a, "H1.2", oct(27), "F", "transfer", -2, "")

	type edge struct{ In, Out, InXHall, OutXHall, InXSet, OutXSet int }
	read := func(windows ...FarmWindow) map[string]edge {
		out := map[string]edge{}
		for _, r := range f.read(LeafQuery{Windows: windows}).Leaves {
			if r.FarmID == f.a && r.Date.After(oct(24)) && r.Date.Before(oct(28)) && r.TransferIn.F+r.TransferOut.F > 0 {
				out[r.Code+" "+r.Date.String()] = edge{r.TransferIn.F, r.TransferOut.F, r.TransferInXHall.F, r.TransferOutXHall.F, r.TransferInXSet.F, r.TransferOutXSet.F}
			}
		}
		return out
	}
	a := FarmWindow{FarmID: f.a, From: oct(10), To: oct(31)}
	diff(t, "farm A alone", map[string]edge{
		"H1.1 2026-10-25": {0, 5, 0, 5, 0, 0},
		"S2 2026-10-25":   {5, 0, 5, 0, 0, 0},
		"H1.2 2026-10-26": {3, 0, 3, 0, 3, 0},
		"H1.2 2026-10-27": {0, 2, 0, 2, 0, 2},
	}, read(a))
	diff(t, "farms A and B", map[string]edge{
		"H1.1 2026-10-25": {0, 5, 0, 5, 0, 0},
		"S2 2026-10-25":   {5, 0, 5, 0, 0, 0},
		"H1.2 2026-10-26": {3, 0, 3, 0, 0, 0},
		"H1.2 2026-10-27": {0, 2, 0, 2, 0, 0},
	}, read(a, FarmWindow{FarmID: f.b, From: oct(1), To: oct(10)}))
}

// TestReadLeafDaysChips: the record types of each farm's chip window.
func TestReadLeafDaysChips(t *testing.T) {
	f := newLeafFarms(t)
	read := func(w FarmWindow) []string {
		return f.read(LeafQuery{Windows: []FarmWindow{w}, WithChips: true}).Chips
	}
	diff(t, "A 10–31.10", []string{"mortalitate", "sacrificare", "transfer", "populare", "vanzare", "hrana", "cantarire", "oua"},
		read(FarmWindow{FarmID: f.a, From: oct(10), To: oct(31)}))
	// Rows of 30–31.10 with the chips of 22–31.10: only the legacy emptying row (mortality).
	diff(t, "A chips 22–31.10", []string{"mortalitate"},
		read(FarmWindow{FarmID: f.a, From: oct(30), To: oct(31), ChipFrom: oct(22), ChipTo: oct(31)}))
	diff(t, "A 23–31.10", []string{}, read(FarmWindow{FarmID: f.a, From: oct(23), To: oct(31)}))
}

// TestReadLeafDaysFarms: farms come in the query's order; an unknown farm
// gives no rows; an invalid query is refused before the database.
func TestReadLeafDaysFarms(t *testing.T) {
	f := newLeafFarms(t)
	ctx := context.Background()
	a := FarmWindow{FarmID: f.a, From: oct(10), To: oct(12)}
	b := FarmWindow{FarmID: f.b, From: oct(1), To: oct(10)}
	for _, order := range [][]FarmWindow{{a, b}, {b, a}} {
		d := f.read(LeafQuery{Windows: order})
		if len(d.Farms) != 2 || d.Farms[0].FarmID != order[0].FarmID || d.Farms[1].FarmID != order[1].FarmID || d.Farms[1].From != order[1].From {
			t.Errorf("farms %+v, want the windows' order", d.Farms)
		}
		if d.Farms[0].FarmType == "" || len(d.Leaves) != 4*3+1*10 {
			t.Errorf("farm type %q, %d leaf rows, want 22", d.Farms[0].FarmType, len(d.Leaves))
		}
	}
	unknown := f.read(LeafQuery{Windows: []FarmWindow{{FarmID: uuid.New(), From: oct(1), To: oct(2)}}})
	if len(unknown.Farms)+len(unknown.Leaves)+len(unknown.Units)+len(unknown.Seeds) != 0 || unknown.Chips == nil {
		t.Errorf("unknown farm = %+v", unknown)
	}
	empty := f.read(LeafQuery{})
	if empty.Farms == nil || empty.Leaves == nil || empty.Units == nil || empty.Seeds == nil || empty.Chips == nil {
		t.Errorf("no windows = %+v, want empty lists", empty)
	}
	for name, q := range map[string]LeafQuery{
		"farm twice": {Windows: []FarmWindow{a, a}},
		"no days":    {Windows: []FarmWindow{{FarmID: f.a}}},
	} {
		if _, err := ReadLeafDays(ctx, f.d.App, q); !errors.Is(err, ErrLeafQuery) {
			t.Errorf("%s: err %v, want ErrLeafQuery", name, err)
		}
	}
}
