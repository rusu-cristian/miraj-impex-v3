package calc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// scopeOf is the scope of the fixture's section code ("" = the whole farm A).
func (f *fixture) scopeOf(code string) Scope {
	if code == "" {
		return Scope{FarmID: f.farmA}
	}
	id := f.sec[code]
	return Scope{FarmID: f.farmA, SectionID: &id}
}

// weighings adds the weighings of TestReadLatestWeighings.
func (f *fixture) weighings() {
	f.t.Helper()
	ins := `insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g, deleted_at)
		values ($1, $2, $3, $4, $5, $6, $7)`
	weigh := func(farm uuid.UUID, code string, d timex.Day, sex, g string, deleted bool) {
		var at *time.Time
		if deleted {
			now := testdb.Now()
			at = &now
		}
		f.exec(ins, f.entry("weighing", farm, nil, d), farm, f.sec[code], d, sex, g, at)
	}
	weigh(f.farmA, "H5.2", jan(11), "F", "1900", false)
	weigh(f.farmA, "H5.1", jan(12), "F", "2000", false)
	weigh(f.farmA, "H5.1", jan(13), "F", "2100", false)
	weigh(f.farmA, "H6.1", jan(13), "F", "2050", false)
	weigh(f.farmA, "H6.1", jan(12), "M", "3000", false)
	weigh(f.farmA, "H6.1", jan(13), "M", "9999", true)
	weigh(f.farmB, "T1", jan(13), "F", "1500", false)
}

// TestScopeReaders: base (§5.5 "entered from outside the scope"), removals
// and the latest weighings per scope on the fixture (10–13.01).
func TestScopeReaders(t *testing.T) {
	f := newFixture(t)
	f.weighings()
	ctx := t.Context()
	type figures struct {
		Base, Deaths, Sold PerSex[int]
		WeightF, WeightM   string // "code date g", "" without one
	}
	weight := func(w *Weighing) string {
		if w == nil {
			return ""
		}
		return w.Code + " " + w.Date.String() + " " + w.AvgWeightG.String()
	}
	for _, tc := range []struct {
		name, code string
		want       figures
	}{
		// ♀ 60 from T1 (peer in B) + 40 without a peer from B; ♂ 10. Internal moves and the +2 adjustment never count.
		{"farm", "", figures{PerSex[int]{100, 10}, PerSex[int]{4, 1}, PerSex[int]{10, 3},
			"H5.1 2026-01-13 2100", "H6.1 2026-01-12 3000"}},
		// H5: the same arrivals; its moves out to H6.1 don't count. Deaths ♀ 3 (H5.1) + cull 1 (H5.2).
		{"hall", "H5", figures{PerSex[int]{100, 0}, PerSex[int]{4, 0}, PerSex[int]{10, 0},
			"H5.1 2026-01-13 2100", ""}},
		// H6: ♂ 10 from T1; ♀ 5 from H5.1 (peer in the farm, outside the hall) and ♀ 3 without a peer (outside
		// any hall, although inside the farm).
		{"hall with an internal move in", "H6", figures{PerSex[int]{8, 10}, PerSex[int]{0, 1}, PerSex[int]{0, 3},
			"H6.1 2026-01-13 2050", "H6.1 2026-01-12 3000"}},
		{"compartment", "H5.1", figures{PerSex[int]{60, 0}, PerSex[int]{3, 0}, PerSex[int]{10, 0},
			"H5.1 2026-01-13 2100", ""}},
		{"compartment with an arrival without peer", "H5.2", figures{PerSex[int]{40, 0}, PerSex[int]{1, 0}, PerSex[int]{},
			"H5.2 2026-01-11 1900", ""}},
		{"section without parent, never used", "H7", figures{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := f.scopeOf(tc.code)
			var got figures
			var err error
			if got.Base, err = ScopeBase(ctx, f.d.App, s, jan(10), jan(13)); err != nil {
				t.Fatal(err)
			}
			r, err := ScopeRemovals(ctx, f.d.App, s, jan(10), jan(13))
			if err != nil {
				t.Fatal(err)
			}
			got.Deaths, got.Sold = r.Deaths, r.Sold
			w, err := ReadScopeLatestWeighings(ctx, f.d.App, s, jan(10), jan(13))
			if err != nil {
				t.Fatal(err)
			}
			got.WeightF, got.WeightM = weight(w.Farm.F), weight(w.Farm.M)
			if got != tc.want {
				t.Errorf("%s = %+v, want %+v", tc.code, got, tc.want)
			}
		})
	}

	// A range after the arrivals has no arrivals in it, but the birds alive at the end of 10.01 are its opening
	// balance (M7-D11): H5.1 ♀ 62 and H5.2 ♀ 40.
	if got, err := ScopeBase(ctx, f.d.App, f.scopeOf("H5"), jan(11), jan(13)); err != nil || got != (PerSex[int]{102, 0}) {
		t.Errorf("H5 base from 11.01 = %+v, %v; want ♀ 102 (opening)", got, err)
	}
	for name, call := range map[string]func() error{
		"ScopeBase":     func() error { _, err := ScopeBase(ctx, f.d.App, f.scopeOf("H5"), jan(13), jan(12)); return err },
		"ScopeRemovals": func() error { _, err := ScopeRemovals(ctx, f.d.App, f.scopeOf("H5"), jan(13), jan(12)); return err },
		"ReadScopeLatestWeighings": func() error {
			_, err := ReadScopeLatestWeighings(ctx, f.d.App, f.scopeOf("H5"), jan(13), jan(12))
			return err
		},
	} {
		if err := call(); !errors.Is(err, errRange) {
			t.Errorf("%s reversed range: err = %v, want errRange", name, err)
		}
	}
}

// TestScopeReadersMatchFarm (criterion 5): on the farm scope the scope
// readers give FarmBase, FarmRemovals and ReadLatestWeighings, on both farms
// and several ranges.
func TestScopeReadersMatchFarm(t *testing.T) {
	f := newFixture(t)
	f.weighings()
	ctx := t.Context()
	for _, farm := range []uuid.UUID{f.farmA, f.farmB} {
		for _, r := range [][2]timex.Day{{jan(5), jan(13)}, {jan(10), jan(12)}, {jan(11), jan(13)}, {jan(13), jan(13)}} {
			from, to := r[0], r[1]
			s := Scope{FarmID: farm}
			base, err := FarmBase(ctx, f.d.App, farm, from, to)
			if err != nil {
				t.Fatal(err)
			}
			scopeBase, err := ScopeBase(ctx, f.d.App, s, from, to)
			if err != nil {
				t.Fatal(err)
			}
			if base != scopeBase {
				t.Errorf("%s %s–%s: scope base %+v, FarmBase %+v", farm, from, to, scopeBase, base)
			}
			rem, err := FarmRemovals(ctx, f.d.App, farm, from, to)
			if err != nil {
				t.Fatal(err)
			}
			scopeRem, err := ScopeRemovals(ctx, f.d.App, s, from, to)
			if err != nil {
				t.Fatal(err)
			}
			if rem != scopeRem {
				t.Errorf("%s %s–%s: scope removals %+v, FarmRemovals %+v", farm, from, to, scopeRem, rem)
			}
			w, err := ReadLatestWeighings(ctx, f.d.App, farm, from, to)
			if err != nil {
				t.Fatal(err)
			}
			scopeW, err := ReadScopeLatestWeighings(ctx, f.d.App, s, from, to)
			if err != nil {
				t.Fatal(err)
			}
			if !sameWeighings(w, scopeW) {
				t.Errorf("%s %s–%s: scope weighings %+v, ReadLatestWeighings %+v", farm, from, to, scopeW, w)
			}
		}
	}
}

func sameWeighings(a, b LatestWeighings) bool {
	same := func(x, y *Weighing) bool {
		if x == nil || y == nil {
			return x == y
		}
		return x.SectionID == y.SectionID && x.Code == y.Code && x.Date == y.Date && x.AvgWeightG.Equal(y.AvgWeightG) &&
			x.AliveEnd == y.AliveEnd
	}
	if !same(a.Farm.F, b.Farm.F) || !same(a.Farm.M, b.Farm.M) || len(a.Sections) != len(b.Sections) {
		return false
	}
	for id, w := range a.Sections {
		if !same(w.F, b.Sections[id].F) || !same(w.M, b.Sections[id].M) {
			return false
		}
	}
	return true
}

func TestScopeReadersFailWithTheContext(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := f.scopeOf("H5")
	for name, call := range map[string]func() error{
		"ScopeBase":     func() error { _, err := ScopeBase(ctx, f.d.App, s, jan(10), jan(13)); return err },
		"ScopeRemovals": func() error { _, err := ScopeRemovals(ctx, f.d.App, s, jan(10), jan(13)); return err },
		"ReadScopeLatestWeighings": func() error {
			_, err := ReadScopeLatestWeighings(ctx, f.d.App, s, jan(10), jan(13))
			return err
		},
	} {
		if err := call(); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: err = %v, want context.Canceled", name, err)
		}
	}
}
