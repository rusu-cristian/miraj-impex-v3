package farms_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// seededPrincipal is the dev seed's user with login as a principal.
func seededPrincipal(t *testing.T, d dbq.DBTX, login string) auth.Principal {
	t.Helper()
	var (
		p    auth.Principal
		role string
	)
	err := d.QueryRow(t.Context(), `select u.id, u.name, u.role,
		coalesce(array(select uf.farm_id from user_farm uf where uf.user_id = u.id), '{}')
		from app_user u where u.login = $1`, login).Scan(&p.UserID, &p.Name, &role, &p.FarmIDs)
	if err != nil {
		t.Fatalf("user %q: %v", login, err)
	}
	p.Role = auth.Role(role)
	return p
}

// seededJournal reads one Jurnal page on the seed at the frozen clock.
func seededJournal(t *testing.T, d dbq.DBTX, in farms.JournalInput) farms.JournalResponse {
	t.Helper()
	in.Today, in.Now = testdb.Today, testdb.Now()
	res, err := farms.BuildJournal(t.Context(), d, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// seededNext reads the page after res.
func seededNext(t *testing.T, d dbq.DBTX, in farms.JournalInput, res farms.JournalResponse) farms.JournalResponse {
	t.Helper()
	if res.NextCursor == nil {
		t.Fatal("no nextCursor")
	}
	c, err := farms.ParseJournalCursor(*res.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	in.Cursor = &c
	return seededJournal(t, d, in)
}

// seededLine is a row as "dd.mm hh:mm author · summary · F · M".
func seededLine(r farms.JournalRow) string {
	at, author := "–", "–"
	if r.At != nil {
		at = r.At.Time.In(timex.Chisinau).Format("15:04")
	}
	if r.Author != nil {
		author = *r.Author
	}
	s := r.Date.String() + " " + at + " " + author + " · " + r.Summary
	if r.Figures.F != nil {
		s += fmt.Sprintf(" · F %d", *r.Figures.F)
	}
	if r.Figures.M != nil {
		s += fmt.Sprintf(" · M %d", *r.Figures.M)
	}
	return s
}

func seededLines(rows []farms.JournalRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, seededLine(r))
	}
	return out
}

// T10 criterion 4: Hîrbovăț's page 1 for the owner is the 15 rows of
// 12.11–18.11 the plan computed from the event log (S4 Păsări board names
// and figures), with the 13.11 and 12.11 rows left for page 2.
func TestJournalSeededPage1(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm, _ := seria2025(t, d.App)
	in := farms.JournalInput{FarmID: farm, Principal: seededPrincipal(t, d.App, "proprietar")}
	page1 := seededJournal(t, d.App, in)
	want := []string{
		"2026-11-18 13:16 Ion Rusu · Vânzare · H6.1, H6.2 · F -1831 · M -289",
		"2026-11-18 08:44 Dr. Ceban · Hrană zilnică · 8 din 8 rânduri · 2 457,9 kg",
		"2026-11-18 08:27 Dr. Ceban · Ouă · H5, H6 · 5 914 ouă",
		"2026-11-18 08:15 Dr. Ceban · Mortalitate · 4 secțiuni · F -3 · M 0",
		"2026-11-17 11:42 Ion Rusu · Vânzare · H6.2 · F -424 · M -144",
		"2026-11-17 08:36 Dr. Ceban · Hrană zilnică · 8 din 8 rânduri · 2 547,1 kg",
		"2026-11-17 08:19 Dr. Ceban · Ouă · H5, H6 · 5 892 de ouă",
		"2026-11-17 08:07 Dr. Ceban · Mortalitate · 4 secțiuni · F -7 · M 0",
		"2026-11-16 13:25 Ion Rusu · Vânzare · H6.2 · F -807 · M -57",
		"2026-11-16 08:41 Dr. Ceban · Hrană zilnică · 8 din 8 rânduri · 2 684,4 kg",
		"2026-11-16 08:25 Dr. Ceban · Ouă · H5, H6 · 5 848 de ouă",
		"2026-11-16 08:12 Dr. Ceban · Mortalitate · 4 secțiuni · F 0 · M 0",
		"2026-11-15 12:08 Ion Rusu · Vânzare · H6.2 · F -1077",
		"2026-11-14 13:34 Ion Rusu · Vânzare · H7.1, H7.2 · F -6915 · M -639",
		"2026-11-14 12:17 Ion Rusu · Vânzare · H6.2 · F -305 · M -53",
	}
	if got := seededLines(page1.Rows); !slices.Equal(got, want) {
		t.Errorf("page 1 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if page1.NextCursor == nil {
		t.Fatal("page 1 has no nextCursor")
	}
	for _, r := range page1.Rows {
		corrected := r.Date.String() == "2026-11-17" && strings.HasPrefix(r.Summary, "Mortalitate")
		switch {
		case corrected && (r.Corrected == nil || r.Corrected.By != "Ion Rusu" || r.Corrected.At.String() != "2026-11-18T10:12:00+02:00"):
			t.Errorf("17.11 mortality corrected = %+v", r.Corrected)
		case !corrected && r.Corrected != nil:
			t.Errorf("%s: corrected = %+v", seededLine(r), r.Corrected)
		}
		// The owner corrects or deletes everyone's rows, Dr. Ceban's too, and edits none.
		if r.Actions == nil || *r.Actions != (farms.JournalActions{Correct: true, Delete: true}) {
			t.Errorf("%s: owner actions = %+v", seededLine(r), r.Actions)
		}
		if r.SAPT == nil || r.Source != dbq.RecordSourceManual || r.EntryID == nil {
			t.Errorf("%s: sapt %v, source %q, entryId %v", seededLine(r), r.SAPT, r.Source, r.EntryID)
		}
	}
	if s := page1.Rows[3].Sections; !slices.Equal(s, []string{"H5.1", "H5.2", "H6.1", "H6.2"}) {
		t.Errorf("18.11 mortality sections = %v", s)
	}

	page2 := seededNext(t, d.App, in, page1)
	want = []string{
		"2026-11-13 10:30 Ion Rusu · Livrare · 25 640 kg Breeder 2",
		"2026-11-12 11:00 Ion Rusu · Vânzare · H7.2 · F -1442",
		"2026-11-12 10:30 Ion Rusu · Livrare · 9 000 kg Breeder 2",
		"2026-11-11 08:31 Dr. Ceban · Sacrificare · H5.2 · M -1",
	}
	if got := seededLines(page2.Rows); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("page 2 starts\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Ion Rusu (manager) on his own sale of today: edit, correct and delete.
	mgr := seededJournal(t, d.App, farms.JournalInput{FarmID: farm, Principal: seededPrincipal(t, d.App, "ion.rusu")})
	if a := mgr.Rows[0].Actions; a == nil || *a != (farms.JournalActions{Edit: true, Correct: true, Delete: true}) {
		t.Errorf("manager on his 18.11 sale: actions = %+v", a)
	}
	if a := mgr.Rows[1].Actions; a == nil || *a != (farms.JournalActions{Correct: true, Delete: true}) {
		t.Errorf("manager on Dr. Ceban's 18.11 feed: actions = %+v", a)
	}

	// Latest (the Rezumat's 15 rows) agrees with page 1 for the open cycle on today.
	cycle := openCycle(t, d.App, farm)
	latest, err := farms.Latest(t.Context(), d.App, in.Principal, farm, nil, cycle, testdb.Today, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	if got := seededLines(latest); !slices.Equal(got, seededLines(page1.Rows)) {
		t.Errorf("latest =\n%s\nwant page 1", strings.Join(got, "\n"))
	}
}

// openCycle is the farm's open cycle.
func openCycle(t *testing.T, d dbq.DBTX, farm uuid.UUID) (c calc.Cycle) {
	t.Helper()
	cycles, err := calc.FarmCycles(t.Context(), d, farm)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range cycles {
		if x.EndDate == nil {
			return x.Cycle
		}
	}
	t.Fatal("no open cycle")
	return c
}

// T10 criterion 5: the types filter and the section filter.
func TestJournalSeededFilters(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm, _ := seria2025(t, d.App)
	viewer := seededPrincipal(t, d.App, "observator")
	in := farms.JournalInput{FarmID: farm, Principal: viewer, Types: []string{"mortalitate", "sacrificare", "vanzare"}}
	page1 := seededJournal(t, d.App, in)
	sales, mortality := 0, 0
	for _, r := range page1.Rows {
		switch r.Kind {
		case "sale":
			sales++
		case "daily":
			if strings.HasPrefix(r.Summary, "Mortalitate") {
				mortality++
			}
		}
		if r.Actions == nil || *r.Actions != (farms.JournalActions{}) {
			t.Errorf("%s: viewer actions = %+v", seededLine(r), r.Actions)
		}
	}
	if len(page1.Rows) != 10 || sales != 7 || mortality != 3 || page1.NextCursor == nil {
		t.Errorf("types page 1: %d rows (%d sales, %d mortality), cursor %v:\n%s", len(page1.Rows), sales, mortality,
			page1.NextCursor, strings.Join(seededLines(page1.Rows), "\n"))
	}
	page2 := seededNext(t, d.App, in, page1)
	if len(page2.Rows) == 0 || seededLine(page2.Rows[0]) != "2026-11-11 08:31 Dr. Ceban · Sacrificare · H5.2 · M -1" {
		t.Errorf("types page 2 starts with %v", seededLines(page2.Rows[:min(1, len(page2.Rows))]))
	}

	var h62 uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select id from section where farm_id = $1 and code = 'H6.2'`, farm).Scan(&h62); err != nil {
		t.Fatal(err)
	}
	in = farms.JournalInput{FarmID: farm, Principal: viewer, SectionID: &h62, Limit: farms.JournalMaxLimit}
	res := seededJournal(t, d.App, in)
	rows := res.Rows
	for res.NextCursor != nil {
		res = seededNext(t, d.App, in, res)
		rows = append(rows, res.Rows...)
	}
	if len(rows) < 10 {
		t.Errorf("H6.2: %d rows", len(rows))
	}
	for _, r := range rows {
		if !slices.Contains(r.Sections, "H6.2") {
			t.Errorf("H6.2 filter: %s names %v", seededLine(r), r.Sections)
		}
	}
}

// T10 criterion 6: Seria 2025 at Hîrbovăț holds only the migration entry,
// so its Jurnal is its two cycle rows: the end on page 1 (the 7 days ending
// on 28.01.2026), the start on page 2.
func TestJournalSeededSeria2025(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm, c := seria2025(t, d.App)
	in := farms.JournalInput{FarmID: farm, CycleID: &c.ID, Principal: seededPrincipal(t, d.App, "proprietar")}
	page1 := seededJournal(t, d.App, in)
	page2 := seededNext(t, d.App, in, page1)
	got := append(seededLines(page1.Rows), seededLines(page2.Rows)...)
	want := []string{"2026-01-28 – – · Ciclu încheiat · Seria 2025", "2025-03-07 – – · Ciclu început · Seria 2025"}
	if !slices.Equal(got, want) || len(page1.Rows) != 1 || page2.NextCursor != nil {
		t.Errorf("Seria 2025 = %v (page 1 %d rows, page 2 cursor %v), want %v", got, len(page1.Rows), page2.NextCursor, want)
	}
	for _, r := range append(page1.Rows, page2.Rows...) {
		if r.Kind != farms.JournalKindCycle || r.CycleID == nil || *r.CycleID != c.ID || r.Actions != nil {
			t.Errorf("cycle row = %+v", r)
		}
	}
}

// The Telița side of the migrated Telița → Hîrbovăț transfers, signed for
// Telița, and the imported rows' author null with source "migration".
func TestJournalSeededTransferBothFarms(t *testing.T) {
	d := testdb.NewSeeded(t)
	var telita uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select id from farm where name_key = 'telita'`).Scan(&telita); err != nil {
		t.Fatal(err)
	}
	farm, _ := seria2025(t, d.App)
	owner := seededPrincipal(t, d.App, "proprietar")
	find := func(f uuid.UUID) farms.JournalRow {
		t.Helper()
		in := farms.JournalInput{FarmID: f, Principal: owner, Types: []string{"transfer"}, Limit: farms.JournalMaxLimit}
		res := seededJournal(t, d.App, in)
		rows := res.Rows
		for res.NextCursor != nil {
			res = seededNext(t, d.App, in, res)
			rows = append(rows, res.Rows...)
		}
		for _, r := range rows {
			if r.Kind == "transfer" && r.Date.String() == "2026-02-22" {
				return r
			}
		}
		t.Fatalf("no 22.02.2026 transfer in %v", seededLines(rows))
		return farms.JournalRow{}
	}
	in, out := find(farm), find(telita)
	// One save, named on each farm with that farm's sections (6 arrivals, 2 departures).
	if *in.EntryID != *out.EntryID || in.Summary != "Transfer · Telița → Hîrbovăț · 6 secțiuni" ||
		out.Summary != "Transfer · Telița → Hîrbovăț · 2 secțiuni" || len(in.Sections) != 6 || len(out.Sections) != 2 {
		t.Errorf("names: Hîrbovăț %q %v, Telița %q %v", in.Summary, in.Sections, out.Summary, out.Sections)
	}
	if in.Figures.M == nil || out.Figures.M == nil || *in.Figures.M != 3024 || *out.Figures.M != -3024 {
		t.Errorf("figures: Hîrbovăț %+v, Telița %+v", in.Figures, out.Figures)
	}
	if in.Author != nil || in.At != nil || in.Source != dbq.RecordSourceMigration {
		t.Errorf("imported row: author %v, at %v, source %q", in.Author, in.At, in.Source)
	}
}

// T10 criterion 7: no response, for any role, holds a price key or a lei
// figure; delivery rows carry kg only. Every page of Hîrbovăț's whole Jurnal.
func TestJournalSeededNoPrice(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm, _ := seria2025(t, d.App)
	for _, login := range []string{"proprietar", "ion.rusu", "observator"} {
		in := farms.JournalInput{FarmID: farm, Principal: seededPrincipal(t, d.App, login), Limit: farms.JournalMaxLimit}
		res := seededJournal(t, d.App, in)
		deliveries := 0
		for {
			for _, key := range jsonKeys(t, res) {
				if priceKey(key) {
					t.Errorf("%s: response has the key %q", login, key)
				}
			}
			for _, r := range res.Rows {
				if r.Kind == "delivery" {
					deliveries++
					fb, err := json.Marshal(r.Figures)
					if err != nil {
						t.Fatal(err)
					}
					if !strings.HasPrefix(string(fb), `{"kg":`) || strings.Count(string(fb), ":") != 1 {
						t.Errorf("%s: delivery figures %s", login, fb)
					}
				}
			}
			if res.NextCursor == nil {
				break
			}
			res = seededNext(t, d.App, in, res)
		}
		if deliveries == 0 {
			t.Errorf("%s: no delivery row walked", login)
		}
	}
}

// jsonKeys are every object key of v's JSON, at any depth.
func jsonKeys(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var keys []string
	var walk func(x any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			for k, y := range x {
				keys = append(keys, k)
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(doc)
	return keys
}

// priceKey reports whether a JSON key names lei or a price ("lei",
// "totalLei", "pricePerKg", "deliveryLei", …).
func priceKey(key string) bool {
	k := strings.ToLower(key)
	return k == "lei" || strings.HasPrefix(k, "price") || strings.HasPrefix(k, "total") ||
		strings.Contains(key, "Lei") || strings.Contains(key, "Price")
}

// T13 (M9-D2): a Jurnal row the entry routes do not serve has no actions:
// a multi-pair transfer, an imported row; a servable transfer keeps them.
func TestJournalSeededActionsUnserved(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm, _ := seria2025(t, d.App)
	in := farms.JournalInput{FarmID: farm, Principal: seededPrincipal(t, d.App, "ion.rusu"), Types: []string{"transfer"}, Limit: farms.JournalMaxLimit}
	res := seededJournal(t, d.App, in)
	rows := res.Rows
	for res.NextCursor != nil {
		res = seededNext(t, d.App, in, res)
		rows = append(rows, res.Rows...)
	}
	multi, imported, simple := 0, 0, 0
	for _, r := range rows {
		if r.EntryID == nil {
			continue
		}
		switch {
		case strings.Contains(r.Summary, "secțiuni"):
			multi++
			if r.Actions == nil || *r.Actions != (farms.JournalActions{}) {
				t.Errorf("%s: multi-pair actions = %+v", seededLine(r), r.Actions)
			}
		case r.Source == dbq.RecordSourceMigration:
			imported++
			if r.Actions == nil || *r.Actions != (farms.JournalActions{}) {
				t.Errorf("%s: imported actions = %+v", seededLine(r), r.Actions)
			}
		default:
			simple++
			if r.Actions == nil || !r.Actions.Correct {
				t.Errorf("%s: simple transfer actions = %+v, want correct", seededLine(r), r.Actions)
			}
		}
	}
	if multi == 0 || simple == 0 {
		t.Fatalf("multi %d, imported %d, simple %d among %v", multi, imported, simple, seededLines(rows))
	}
}
