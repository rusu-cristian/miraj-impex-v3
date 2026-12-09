package alerts_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb/seed"
)

// TestMain serves the whole test binary (the in-package rules tests need no
// database): the seeded tests here take testdb.NewSeeded.
func TestMain(m *testing.M) { seed.Main(m) }

func farmRef(t *testing.T, db dbq.DBTX, key string) alerts.FarmRef {
	t.Helper()
	var f alerts.FarmRef
	if err := db.QueryRow(t.Context(), `select id, name from farm where name_key = $1`, key).Scan(&f.ID, &f.Name); err != nil {
		t.Fatalf("farm %q: %v", key, err)
	}
	return f
}

func sameDec(a, b *decimal.Decimal) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// TestSectionWindowEqualsSectionsOnDay: the one range query gives, on every
// day of 10.11–18.11.2026, what CalcSectionFeedDay gives day by day, section
// by section and sex by sex (M8-D6).
func TestSectionWindowEqualsSectionsOnDay(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	from, to := timex.MustDay(2026, time.November, 10), timex.MustDay(2026, time.November, 18)
	for _, key := range []string{"hirbovat", "telita"} {
		farm := farmRef(t, d.App, key)
		rows, err := dbq.New(d.App).AlertsSectionWindow(ctx, dbq.AlertsSectionWindowParams{FarmID: farm.ID, FromDay: from, ToDay: to})
		if err != nil {
			t.Fatal(err)
		}
		type k struct {
			sec uuid.UUID
			sex dbq.Sex
			day timex.Day
		}
		got := map[k]dbq.AlertsSectionWindowRow{}
		for _, r := range rows {
			got[k{r.SectionID, r.Sex, r.Day}] = r
		}
		want := 0
		for day := from; !day.After(to); day = day.AddDays(1) {
			secs, err := calc.SectionsOnDay(ctx, d.App, farm.ID, day)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range secs {
				for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
					want++
					r, ok := got[k{s.SectionID, sex, day}]
					if !ok {
						t.Fatalf("%s %s %s %s: no window row", key, s.Code, sex, day)
					}
					pick := func(p calc.PerSex[int]) int {
						if sex == dbq.SexF {
							return p.F
						}
						return p.M
					}
					flag := func(p calc.PerSex[bool]) bool {
						if sex == dbq.SexF {
							return p.F
						}
						return p.M
					}
					g := s.G.M
					if sex == dbq.SexF {
						g = s.G.F
					}
					var rg *decimal.Decimal
					if r.G.Valid {
						rg = &r.G.Decimal
					}
					if int(r.AliveStart) != pick(s.AliveStart) || int(r.AliveEnd) != pick(s.AliveEnd) ||
						r.MortalityEntered != flag(s.MortalityEntered) || r.Fed != flag(s.Fed) || !sameDec(rg, g) ||
						r.HallID != s.HallID || r.HallCode != s.HallCode {
						t.Errorf("%s %s %s %s: window %+v, SectionsOnDay %+v", key, s.Code, sex, day, r, s)
					}
				}
			}
		}
		if len(rows) != want {
			t.Errorf("%s: %d window rows, want %d (a section × sex × day each)", key, len(rows), want)
		}
	}
}

func at(t *testing.T, h, m int) time.Time {
	t.Helper()
	return time.Date(2026, time.November, 18, h, m, 0, 0, timex.Chisinau)
}

// TestForFarmHirbovat: the figures of the boards and goldens 14 and 34 as of
// 18.11.2026 (owner, 12:00).
func TestForFarmHirbovat(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	farm := farmRef(t, d.App, "hirbovat")
	today := timex.MustDay(2026, time.November, 18)
	set, err := alerts.ForFarm(ctx, d.App, alerts.Input{Farm: farm, Today: today, Now: at(t, 12, 0), WithUnpriced: true})
	if err != nil {
		t.Fatal(err)
	}
	if set.Empty != nil || set.Sapt == nil || *set.Sapt != 59 || !set.MissingTodayIn {
		t.Errorf("Empty %v Sapt %v MissingTodayIn %v, want open, SAPT 59, true", set.Empty, set.Sapt, set.MissingTodayIn)
	}

	// Golden 14: H5 and H6 are below the guide (57,6%) since 01.11.2026.
	since := timex.MustDay(2026, time.November, 1)
	if len(set.Lay) != 2 || set.Lay[0].Hall != "H5" || set.Lay[1].Hall != "H6" {
		t.Fatalf("Lay = %+v, want H5 and H6", set.Lay)
	}
	for _, l := range set.Lay {
		if l.Day != today || l.Sapt != 59 || l.Since != since {
			t.Errorf("%s: day %s SAPT %d since %s, want 18.11 SAPT 59 since 01.11", l.Hall, l.Day, l.Sapt, l.Since)
		}
	}
	if got := set.Lay[0].Pct.Round(1).String(); got != "45.3" {
		t.Errorf("H5 lay = %s, want 45.3", got)
	}
	if got := set.Lay[0].DiffPts.Round(1).String(); got != "-12.3" {
		t.Errorf("H5 diff = %s, want -12.3", got)
	}
	if got := set.Lay[1].Pct.Round(1).String(); got != "34.9" {
		t.Errorf("H6 lay = %s, want 34.9", got)
	}

	if len(set.Feed) != 0 || len(set.Stock) != 0 {
		t.Errorf("Feed %+v, Stock %+v, want none", set.Feed, set.Stock)
	}

	// Golden 34: Hrană ♀ of H7.1 and H7.2 on 13.11.2026, nothing else.
	if len(set.Missing) != 2 {
		t.Fatalf("Missing = %+v, want H7.1 and H7.2", set.Missing)
	}
	for i, want := range []struct {
		section string
		alive   int
	}{{"H7.1", 4224}, {"H7.2", 2691}} {
		m := set.Missing[i]
		if m.Section != want.section || m.Form != alerts.FormFeedDaily || m.Sex == nil || *m.Sex != dbq.SexF ||
			m.Day != timex.MustDay(2026, time.November, 13) || m.Sapt != 58 || m.Alive.F != want.alive || m.Alive.M != 0 ||
			m.LastG == nil || !m.LastG.Equal(decimal.NewFromInt(155)) {
			t.Errorf("Missing[%d] = %+v, want %s ♀ Hrană 13.11 SAPT 58, ♀ %d alive, ieri 155 g", i, m, want.section, want.alive)
		}
	}

	// Golden 29: four unpriced deliveries, 18 160 kg, by type.
	u := set.Unpriced
	if u == nil || u.Count != 4 || !u.Kg.Equal(decimal.NewFromInt(18160)) ||
		u.From != timex.MustDay(2026, time.February, 17) || u.To != timex.MustDay(2026, time.November, 12) {
		t.Fatalf("Unpriced = %+v, want 4 · 18 160 kg · 17.02–12.11.2026", u)
	}
	if len(u.ByType) != 2 || u.ByType[0].Type != "Breeder 2" || u.ByType[0].Count != 2 || !u.ByType[0].Kg.Equal(decimal.NewFromInt(11000)) ||
		u.ByType[1].Type != "Cocoși" || u.ByType[1].Count != 2 || !u.ByType[1].Kg.Equal(decimal.NewFromInt(7160)) {
		t.Errorf("Unpriced.ByType = %+v, want Breeder 2 2 · 11 000 and Cocoși 2 · 7 160", u.ByType)
	}

	// The vet's set skips lay, feed and stock; the viewer's has no unpriced.
	vet, err := alerts.ForFarm(ctx, d.App, alerts.Input{Farm: farm, Today: today, Now: at(t, 12, 0), MissingOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(vet.Missing) != 2 || len(vet.Lay) != 0 || vet.Unpriced != nil {
		t.Errorf("MissingOnly set = %+v, want the 2 missing rows only", vet)
	}

	// At 10:40 today is out of the window; the seed has no gap today, so the rows stay.
	early, err := alerts.ForFarm(ctx, d.App, alerts.Input{Farm: farm, Today: today, Now: at(t, 10, 40)})
	if err != nil {
		t.Fatal(err)
	}
	if early.MissingTodayIn || len(early.Missing) != 2 {
		t.Errorf("10:40: MissingTodayIn %v, %d missing rows, want false and 2", early.MissingTodayIn, len(early.Missing))
	}
}

// TestForFarmTelitaEmpty: a farm without an open cycle is empty since the end
// of its last cycle and has no alert.
func TestForFarmTelitaEmpty(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm := farmRef(t, d.App, "telita")
	set, err := alerts.ForFarm(t.Context(), d.App, alerts.Input{Farm: farm, Today: timex.MustDay(2026, time.November, 18), Now: at(t, 12, 0), WithUnpriced: true})
	if err != nil {
		t.Fatal(err)
	}
	if set.Empty == nil || *set.Empty != timex.MustDay(2026, time.February, 28) {
		t.Errorf("Empty = %v, want 28.02.2026", set.Empty)
	}
	if set.Sapt != nil || len(set.Lay)+len(set.Feed)+len(set.Missing)+len(set.Stock) != 0 || set.Unpriced != nil {
		t.Errorf("set = %+v, want every list empty", set)
	}
}
