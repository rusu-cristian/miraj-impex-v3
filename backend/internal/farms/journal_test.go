package farms

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// journalFixture is the farms fixture plus, at Hîrbovăț:
//
//	15.11 the history import's entry (kind migration) with a mortality row: never a Jurnal row;
//	16.11 a priced delivery Breeder 2 500 kg (10 lei/kg, 5 000 lei);
//	18.11 a Zilnic save saved at 08:15: mortality H5.1 ♀ 1, H5.2 ♂ 0, a soft-deleted H6.1 ♀ 4 row, eggs H5 60 + 40.
func journalFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	H := f.hirbovat
	d := day(2026, time.November, 15)
	mig := f.id(`insert into entry (kind, farm_id, date, source) values ('migration', $1, $2, 'migration')`, H, d)
	f.bird(mig, H, "H6.1", d, "F", "mortality", -3, "")

	breeder := f.id(`insert into feed_type (name, name_key, for_sex) values ('Breeder 2', 'breeder 2', 'F')`)
	d = day(2026, time.November, 16)
	e := f.entry("delivery", H, nil, d)
	f.id(`insert into feed_delivery (entry_id, farm_id, feed_type_id, date, qty_kg, price_per_kg, total_lei, price_input, priced_by, priced_at)
		values ($1, $2, $3, $4, 500, 10, 5000, 'total', $5, $6)`, e, H, breeder, d, f.user, testdb.Now())

	d = today
	e = f.entry("daily", H, nil, d)
	f.exec(`update entry set created_at = $1 where id = $2`, time.Date(2026, time.November, 18, 8, 15, 0, 0, timex.Chisinau), e)
	f.bird(e, H, "H5.2", d, "M", "mortality", 0, "")
	f.bird(e, H, "H5.1", d, "F", "mortality", -1, "")
	f.bird(e, H, "H6.1", d, "F", "mortality", -4, "")
	f.exec(`update bird_event set deleted_at = $1 where entry_id = $2 and qty = -4`, testdb.Now(), e)
	f.id(`insert into egg_production (entry_id, farm_id, section_id, date, cat1, cat2, cat3, hatching_eggs)
		values ($1, $2, $3, $4, 0, 0, 40, 60)`, e, H, f.sec["H5"], d)
	return f
}

// journalLine is a row as "date summary F/M", for compact comparisons.
func journalLine(r JournalRow) string {
	s := r.Date.String() + " " + r.Summary
	if r.Figures.F != nil {
		s += fmt.Sprintf(" F%d", *r.Figures.F)
	}
	if r.Figures.M != nil {
		s += fmt.Sprintf(" M%d", *r.Figures.M)
	}
	return s
}

func journalLines(rows []JournalRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, journalLine(r))
	}
	return out
}

func (f *fixture) journal(in JournalInput) JournalResponse {
	f.t.Helper()
	in.Today, in.Now = today, testdb.Now()
	if in.Principal.Role == "" {
		in.Principal = owner()
	}
	res, err := BuildJournal(f.t.Context(), f.d.App, in)
	if err != nil {
		f.t.Fatal(err)
	}
	if res.Rows == nil {
		f.t.Fatal("rows = nil, want a list")
	}
	return res
}

// next is the page after res, read with the same input.
func (f *fixture) next(in JournalInput, res JournalResponse) JournalResponse {
	f.t.Helper()
	if res.NextCursor == nil {
		f.t.Fatal("no nextCursor")
	}
	c, err := ParseJournalCursor(*res.NextCursor)
	if err != nil {
		f.t.Fatal(err)
	}
	in.Cursor = &c
	return f.journal(in)
}

func TestBuildJournalPages(t *testing.T) {
	f := journalFixture(t)
	in := JournalInput{FarmID: f.hirbovat}
	page1 := f.journal(in)
	want := []string{
		"2026-11-18 Mortalitate · 2 secțiuni · Ouă · H5 · 100 de ouă F-1 M0",
		"2026-11-16 Livrare · 500 kg Breeder 2",
		"2026-11-12 Vânzare · H5.2 F-5",
	}
	if got := journalLines(page1.Rows); !slices.Equal(got, want) {
		t.Errorf("page 1 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	daily := page1.Rows[0]
	if !slices.Equal(daily.Sections, []string{"H5.1", "H5.2", "H5"}) || daily.Figures.Eggs == nil || *daily.Figures.Eggs != 100 ||
		daily.Kind != "daily" || daily.EntryID == nil || daily.SAPT == nil || daily.At == nil || daily.At.String() != "2026-11-18T08:15:00+02:00" || daily.Author == nil || *daily.Author != "Ion" ||
		daily.Source != "manual" || daily.Corrected != nil {
		t.Errorf("daily row = %+v", daily)
	}
	if kg := page1.Rows[1].Figures.Kg; kg == nil || kg.String() != "500" || !slices.Equal(page1.Rows[1].Sections, []string{}) {
		t.Errorf("delivery row = %+v", page1.Rows[1])
	}

	page2 := f.next(in, page1)
	want = []string{
		"2026-11-10 Mortalitate · 1 secțiune F-2",
		"2026-03-02 Transfer · H5.1 → H6.1 F0",
		"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune M10",
		"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune F40",
		"2026-02-22 Transfer · Telița → Hîrbovăț · 1 secțiune F60 M10",
		"2026-02-22 Ciclu început · Seria 2026",
		"2026-01-28 Ciclu încheiat · Seria 2025",
		"2025-03-07 Ciclu început · Seria 2025",
	}
	got := journalLines(page2.Rows)
	// The two 28.02 entries are ordered by their creation instants (wall clock in the fixture).
	if len(got) == len(want) && got[2] != want[2] {
		got[2], got[3] = got[3], got[2]
	}
	if !slices.Equal(got, want) {
		t.Errorf("page 2 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if page2.NextCursor != nil {
		t.Errorf("page 2 nextCursor = %s, want null", *page2.NextCursor)
	}
	move := page2.Rows[1]
	if !slices.Equal(move.Sections, []string{"H5.1", "H6.1"}) || move.Figures.M != nil {
		t.Errorf("move row = %+v", move)
	}
	mark := page2.Rows[5]
	if mark.Kind != JournalKindCycle || mark.CycleMark != CycleMarkStart || mark.CycleID == nil || *mark.CycleID != f.cycleH26 ||
		mark.EntryID != nil || mark.Actions != nil || mark.At != nil || mark.SAPT == nil || *mark.SAPT != 20 {
		t.Errorf("cycle start row = %+v", mark)
	}
	b, err := json.Marshal(mark)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"entryId"`, `"actions"`, `"source"`} {
		if strings.Contains(string(b), key) {
			t.Errorf("cycle row has %s: %s", key, b)
		}
	}
	if !strings.Contains(string(b), `"figures":{}`) || !strings.Contains(string(b), `"sections":[]`) {
		t.Errorf("cycle row = %s", b)
	}

	// A smaller limit pages the window too: 2 rows, then the next 2 with no window.
	in.Limit = 2
	small := f.journal(in)
	if got := journalLines(small.Rows); len(got) != 2 || small.NextCursor == nil {
		t.Fatalf("limit 2 page 1 = %v, cursor %v", got, small.NextCursor)
	}
	small = f.next(in, small)
	want = []string{"2026-11-12 Vânzare · H5.2 F-5", "2026-11-10 Mortalitate · 1 secțiune F-2"}
	if got := journalLines(small.Rows); !slices.Equal(got, want) || small.NextCursor == nil {
		t.Errorf("limit 2 page 2 = %v (cursor %v), want %v", got, small.NextCursor, want)
	}
}

// A transfer shows on both farms with its figures signed for that farm; an
// empty first page still points to the older rows.
func TestBuildJournalOtherSideAndEmptyWindow(t *testing.T) {
	f := journalFixture(t)
	in := JournalInput{FarmID: f.telita}
	page1 := f.journal(in)
	if len(page1.Rows) != 0 || page1.NextCursor == nil {
		t.Fatalf("Telița page 1 = %v, cursor %v; want no row and a cursor", journalLines(page1.Rows), page1.NextCursor)
	}
	page2 := f.next(in, page1)
	got := journalLines(page2.Rows)
	want := []string{
		"2026-02-28 Ciclu încheiat · Seria 2026",
		"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune M-10",
		"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune F-40",
		"2026-02-22 Transfer · Telița → Hîrbovăț · 1 secțiune F-60 M-10",
		"2025-10-07 Populare · 1 secțiune F100 M20",
		"2025-10-07 Ciclu început · Seria 2026",
	}
	if len(got) == len(want) && got[1] != want[1] {
		got[1], got[2] = got[2], got[1]
	}
	if !slices.Equal(got, want) {
		t.Errorf("Telița page 2 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if page2.Rows[3].Sections[0] != "T1" {
		t.Errorf("Telița transfer sections = %v, want Telița's side", page2.Rows[3].Sections)
	}
}

func TestBuildJournalFilters(t *testing.T) {
	f := journalFixture(t)
	all := func(in JournalInput) []string {
		t.Helper()
		in.Limit = JournalMaxLimit
		res := f.journal(in)
		rows := res.Rows
		for res.NextCursor != nil {
			res = f.next(in, res)
			rows = append(rows, res.Rows...)
		}
		return journalLines(rows)
	}
	h5, h51 := f.sec["H5"], f.sec["H5.1"]
	for _, tc := range []struct {
		name string
		in   JournalInput
		want []string
	}{
		{"hall: itself and its compartments, no cycle rows", JournalInput{FarmID: f.hirbovat, SectionID: &h5}, []string{
			"2026-11-18 Mortalitate · 2 secțiuni · Ouă · H5 · 100 de ouă F-1 M0",
			"2026-11-12 Vânzare · H5.2 F-5",
			"2026-11-10 Mortalitate · 1 secțiune F-2",
			"2026-03-02 Transfer · H5.1 → H6.1 F0",
			"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune F40",
			"2026-02-22 Transfer · Telița → Hîrbovăț · 1 secțiune F60 M10",
		}},
		{"compartment", JournalInput{FarmID: f.hirbovat, SectionID: &h51}, []string{
			"2026-11-18 Mortalitate · 2 secțiuni · Ouă · H5 · 100 de ouă F-1 M0",
			"2026-11-10 Mortalitate · 1 secțiune F-2",
			"2026-03-02 Transfer · H5.1 → H6.1 F0",
			"2026-02-22 Transfer · Telița → Hîrbovăț · 1 secțiune F60 M10",
		}},
		{"hrana matches deliveries", JournalInput{FarmID: f.hirbovat, Types: []string{"hrana"}}, []string{
			"2026-11-16 Livrare · 500 kg Breeder 2",
			"2026-02-22 Ciclu început · Seria 2026",
			"2026-01-28 Ciclu încheiat · Seria 2025",
			"2025-03-07 Ciclu început · Seria 2025",
		}},
		{"oua and vanzare", JournalInput{FarmID: f.hirbovat, Types: []string{"oua", "vanzare"}}, []string{
			"2026-11-18 Mortalitate · 2 secțiuni · Ouă · H5 · 100 de ouă F-1 M0",
			"2026-11-12 Vânzare · H5.2 F-5",
			"2026-02-22 Ciclu început · Seria 2026",
			"2026-01-28 Ciclu încheiat · Seria 2025",
			"2025-03-07 Ciclu început · Seria 2025",
		}},
		{"a cycle's rows only", JournalInput{FarmID: f.hirbovat, CycleID: &f.cycleH25}, []string{
			"2026-01-28 Ciclu încheiat · Seria 2025",
			"2025-03-07 Ciclu început · Seria 2025",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := all(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("rows =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}

	// A past cycle's page 1 is the 7 days ending on its end: only the end mark.
	page1 := f.journal(JournalInput{FarmID: f.hirbovat, CycleID: &f.cycleH25})
	if got := journalLines(page1.Rows); !slices.Equal(got, []string{"2026-01-28 Ciclu încheiat · Seria 2025"}) || page1.NextCursor == nil {
		t.Errorf("Seria 2025 page 1 = %v, cursor %v", got, page1.NextCursor)
	}

	for _, tc := range []struct {
		name string
		in   JournalInput
		want error
	}{
		{"another farm's section", JournalInput{FarmID: f.hirbovat, SectionID: ptr(f.sec["T1"])}, ErrSectionNotFound},
		{"an unknown section", JournalInput{FarmID: f.hirbovat, SectionID: ptr(uuid.New())}, ErrSectionNotFound},
		{"another farm's cycle", JournalInput{FarmID: f.hirbovat, CycleID: &f.cycT}, ErrCycleNotFound},
		{"an unknown farm", JournalInput{FarmID: uuid.New()}, ErrFarmNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Today, tc.in.Now, tc.in.Principal = today, testdb.Now(), owner()
			if _, err := BuildJournal(t.Context(), f.d.App, tc.in); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// Actions come from entries.Actions (§3.2): the author's own entry of today
// is editable; a manager or owner corrects; a viewer does nothing.
func TestBuildJournalActions(t *testing.T) {
	f := journalFixture(t)
	author := auth.Principal{UserID: f.user, Role: auth.Owner}
	for _, tc := range []struct {
		name string
		p    auth.Principal
		want JournalActions
	}{
		{"author, today", author, JournalActions{Edit: true, Correct: true, Delete: true}},
		{"another owner", owner(), JournalActions{Correct: true, Delete: true}},
		{"manager", principal(auth.Manager, f.hirbovat), JournalActions{Correct: true, Delete: true}},
		{"viewer", principal(auth.Viewer, f.hirbovat), JournalActions{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := f.journal(JournalInput{FarmID: f.hirbovat, Principal: tc.p})
			if a := res.Rows[0].Actions; a == nil || *a != tc.want {
				t.Errorf("actions = %+v, want %+v", a, tc.want)
			}
		})
	}
	// The 12.11 sale is not today's: its author may only correct it.
	res := f.journal(JournalInput{FarmID: f.hirbovat, Principal: author})
	if a := res.Rows[2].Actions; a == nil || *a != (JournalActions{Correct: true, Delete: true}) {
		t.Errorf("author's past entry actions = %+v", a)
	}
	// A transfer to a farm the manager doesn't have can't be changed by him.
	mgr := principal(auth.Manager, f.hirbovat)
	res = f.next(JournalInput{FarmID: f.hirbovat, Principal: mgr}, f.journal(JournalInput{FarmID: f.hirbovat, Principal: mgr}))
	if a := res.Rows[4].Actions; a == nil || *a != (JournalActions{}) {
		t.Errorf("manager on a Telița → Hîrbovăț transfer: actions = %+v (%s)", a, journalLine(res.Rows[4]))
	}
}

// No Jurnal row carries a price, for any role (plan M6-D9): no key names
// lei or a price, and the delivery's 5 000 lei is nowhere.
func TestBuildJournalNoPrice(t *testing.T) {
	f := journalFixture(t)
	for _, p := range []auth.Principal{owner(), principal(auth.Manager, f.hirbovat), principal(auth.Viewer, f.hirbovat)} {
		in := JournalInput{FarmID: f.hirbovat, Principal: p}
		res := f.journal(in)
		if len(res.Rows) < 2 || res.Rows[1].Kind != "delivery" {
			t.Fatalf("%s: no delivery row", p.Role)
		}
		for {
			if bad := priceLeaks(t, res); len(bad) > 0 {
				t.Errorf("%s: price figures %v", p.Role, bad)
			}
			if res.NextCursor == nil {
				break
			}
			res = f.next(in, res)
		}
	}
}

// priceLeaks walks v's JSON and lists every key that names lei or a price
// and every number equal to a lei figure of the fixtures (5 000).
func priceLeaks(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var bad []string
	var walk func(path string, x any)
	walk = func(path string, x any) {
		switch x := x.(type) {
		case map[string]any:
			for k, y := range x {
				if l := strings.ToLower(k); l == "lei" || strings.HasPrefix(l, "price") || strings.HasPrefix(l, "total") ||
					strings.Contains(k, "Lei") || strings.Contains(k, "Price") {
					bad = append(bad, path+"."+k)
				}
				walk(path+"."+k, y)
			}
		case []any:
			for i, y := range x {
				walk(fmt.Sprintf("%s[%d]", path, i), y)
			}
		case float64:
			if x == 5000 {
				bad = append(bad, path)
			}
		}
	}
	walk("", doc)
	return bad
}

func TestLatest(t *testing.T) {
	f := journalFixture(t)
	cycles, err := calc.FarmCycles(t.Context(), f.d.App, f.hirbovat)
	if err != nil {
		t.Fatal(err)
	}
	c, err := pickCycle(cycles, &f.cycleH26)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Latest(t.Context(), f.d.App, owner(), f.hirbovat, nil, c.Cycle, day(2026, time.November, 10), today)
	if err != nil {
		t.Fatal(err)
	}
	got := journalLines(rows)
	want := []string{
		"2026-11-10 Mortalitate · 1 secțiune F-2",
		"2026-03-02 Transfer · H5.1 → H6.1 F0",
		"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune M10",
		"2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune F40",
		"2026-02-22 Transfer · Telița → Hîrbovăț · 1 secțiune F60 M10",
		"2026-02-22 Ciclu început · Seria 2026",
	}
	if len(got) == len(want) && got[2] != want[2] {
		got[2], got[3] = got[3], got[2]
	}
	if !slices.Equal(got, want) {
		t.Errorf("latest =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	h6 := f.sec["H6"]
	rows, err = Latest(t.Context(), f.d.App, owner(), f.hirbovat, &h6, c.Cycle, today, today)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"2026-03-02 Transfer · H5.1 → H6.1 F0", "2026-02-28 Transfer · Telița → Hîrbovăț · 1 secțiune M10"}
	if got := journalLines(rows); !slices.Equal(got, want) {
		t.Errorf("latest H6 = %v, want %v", got, want)
	}

	// A cycle that ended: its rows up to its end, whatever the day.
	c25, err := pickCycle(cycles, &f.cycleH25)
	if err != nil {
		t.Fatal(err)
	}
	rows, err = Latest(t.Context(), f.d.App, owner(), f.hirbovat, nil, c25.Cycle, today, today)
	if err != nil {
		t.Fatal(err)
	}
	if got := journalLines(rows); len(got) != 2 || rows == nil {
		t.Errorf("latest Seria 2025 = %v", got)
	}
}

func TestJournalCursor(t *testing.T) {
	c := JournalCursor{Date: today, K: time.Date(2026, time.November, 18, 8, 15, 0, 123456000, time.UTC), ID: uuid.New()}
	got, err := ParseJournalCursor(c.String())
	if err != nil || got.Date != c.Date || !got.K.Equal(c.K) || got.ID != c.ID {
		t.Errorf("round trip = %+v, %v; want %+v", got, err, c)
	}
	// Extreme instants are malformed cursors too (SEC-1): the range check, not
	// the database, rejects them.
	tooLate := base64.RawURLEncoding.EncodeToString([]byte("2026-11-18|9223372036854775807|00000000-0000-0000-0000-000000000000"))
	tooEarly := base64.RawURLEncoding.EncodeToString([]byte("2026-11-18|-9223372036854775808|00000000-0000-0000-0000-000000000000"))
	// The cycle-end sentinel (9999-12-31, db/queries/journal.sql) plus 1 µs.
	pastSentinel := base64.RawURLEncoding.EncodeToString([]byte("2026-11-18|253402214400000001|00000000-0000-0000-0000-000000000000"))
	for _, bad := range []string{"", "x", "!!!", "MjAyNi0xMS0xOA", // "2026-11-18"
		"MjAyNi0xMy0wMXwxfDAwMDAwMDAwLTAwMDAtMDAwMC0wMDAwLTAwMDAwMDAwMDAwMA", // a month 13
		tooLate, tooEarly, pastSentinel,
	} {
		if _, err := ParseJournalCursor(bad); err == nil {
			t.Errorf("ParseJournalCursor(%q) = nil error", bad)
		}
	}
}

func TestJournalHandler(t *testing.T) {
	f := journalFixture(t)
	hirbovat := f.hirbovat.String()
	base := "/api/farms/" + hirbovat + "/journal"
	vet := principal(auth.Vet, f.hirbovat)
	viewer := principal(auth.Viewer, f.hirbovat)
	telitaViewer := principal(auth.Viewer, f.telita)
	manager := principal(auth.Manager, f.hirbovat)
	own := owner()
	cursor := JournalCursor{Date: today, K: testdb.Now(), ID: uuid.New()}.String()
	outOfRange := base64.RawURLEncoding.EncodeToString([]byte("2026-11-18|9223372036854775807|00000000-0000-0000-0000-000000000000"))

	for _, tc := range []struct {
		name      string
		caller    *auth.Principal
		path      string
		status    int
		code      string
		issuePath string
		issueCode string
	}{
		{"no session", nil, base, 401, "UNAUTHENTICATED", "", ""},
		{"vet", &vet, base, 403, "FORBIDDEN", "", ""},
		{"viewer on another farm", &telitaViewer, base, 403, "FARM_FORBIDDEN", "", ""},
		{"owner on an unknown farm", &own, "/api/farms/" + uuid.NewString() + "/journal", 404, "NOT_FOUND", "", ""},
		{"another farm's section", &own, base + "?sectionId=" + f.sec["T1"].String(), 404, "NOT_FOUND", "", ""},
		{"another farm's cycle", &own, base + "?cycleId=" + f.cycT.String(), 404, "NOT_FOUND", "", ""},
		{"malformed farm id", &own, "/api/farms/x/journal", 400, "VALIDATION", "id", "bad_type"},
		{"malformed section id", &manager, base + "?sectionId=x", 400, "VALIDATION", "sectionId", "bad_type"},
		{"malformed cursor", &manager, base + "?cursor=x", 400, "VALIDATION", "cursor", "bad_type"},
		{"cursor instant out of range", &manager, base + "?cursor=" + outOfRange, 400, "VALIDATION", "cursor", "bad_type"},
		{"repeated cursor", &manager, base + "?cursor=" + cursor + "&cursor=" + cursor, 400, "VALIDATION", "cursor", "bad_type"},
		{"limit 0", &manager, base + "?limit=0", 400, "VALIDATION", "limit", "out_of_range"},
		{"limit 51", &manager, base + "?limit=51", 400, "VALIDATION", "limit", "out_of_range"},
		{"limit x", &manager, base + "?limit=x", 400, "VALIDATION", "limit", "bad_type"},
		{"unknown type", &manager, base + "?types=oua,lei", 400, "VALIDATION", "types", "out_of_range"},
		{"repeated types", &manager, base + "?types=oua&types=hrana", 400, "VALIDATION", "types", "bad_type"},
		{"unknown parameter", &manager, base + "?period=cycle", 400, "VALIDATION", "period", "unknown_field"},
		{"viewer", &viewer, base, 200, "", "", ""},
		{"manager, every parameter", &manager, base + "?sectionId=" + f.sec["H5"].String() + "&types=mortalitate,oua&limit=50&cycleId=" +
			f.cycleH26.String() + "&cursor=" + cursor, 200, "", "", ""},
		{"owner", &own, base + "?limit=1", 200, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(t, f.journalServer(tc.caller), tc.path)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == 200 {
				var res JournalResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(rec.Body.String(), `"rows":[`) || !strings.Contains(rec.Body.String(), `"nextCursor":`) ||
					res.AsOf.String() != "2026-11-18T12:00:00+02:00" {
					t.Errorf("body = %s", rec.Body)
				}
				return
			}
			var body errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code {
				t.Errorf("code = %s, want %s", body.Error.Code, tc.code)
			}
			if tc.issuePath != "" {
				if len(body.Error.Issues) != 1 || body.Error.Issues[0].Path != tc.issuePath || body.Error.Issues[0].Code != tc.issueCode {
					t.Errorf("issues = %+v, want one %s %s", body.Error.Issues, tc.issuePath, tc.issueCode)
				}
			}
		})
	}

	// The owner's limit=1 page: one row and a cursor that reads the next one.
	rec := get(t, f.journalServer(&own), base+"?limit=1")
	var res JournalResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.NextCursor == nil {
		t.Fatalf("limit=1: %s", rec.Body)
	}
	rec = get(t, f.journalServer(&own), base+"?limit=1&cursor="+*res.NextCursor)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Summary != "Livrare · 500 kg Breeder 2" {
		t.Errorf("limit=1 page 2: %s", rec.Body)
	}
}

// journalServer serves the Jurnal route alone (journalRoutes; Routes mounts it
// too), the caller being p (nil: no session middleware ran).
func (f *fixture) journalServer(p *auth.Principal) http.Handler {
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
			}
			next.ServeHTTP(w, r)
		})
	}
	NewHandler(NewService(db.NewStore(f.d.App), f.d.Clock)).journalRoutes(mux, httpx.NewChain(withCaller))
	return mux
}

// The `corrected` tag follows the entry read's rule (M5 COR-1): the latest
// correction (an update not by the author on the creation day) that was not
// undone, never the latest change. The author's own edit after a correction
// leaves the corrector and the correction's instant.
func TestBuildJournalCorrectedFollowsEntryRead(t *testing.T) {
	f := journalFixture(t)
	maria := f.id(`insert into app_user (name, login, password_hash, role) values ('Maria', 'maria', 'x', 'manager')`)
	var mortality uuid.UUID
	if err := f.d.App.QueryRow(t.Context(), `select id from entry where farm_id = $1 and kind = 'daily' and date = '2026-11-10'`,
		f.hirbovat).Scan(&mortality); err != nil {
		t.Fatal(err)
	}
	at := func(h, m int) time.Time { return time.Date(2026, time.November, 11, h, m, 0, 0, timex.Chisinau) }
	audit := func(user uuid.UUID, action string, sameDay bool, when time.Time) {
		t.Helper()
		f.exec(`insert into audit_log (at, user_id, action, entity, entity_id, entry_id, entry_kind, same_day_author, reason)
			values ($1, $2, $3, 'entry', $4, $4, 'daily', $5, case when $5 then null else 'Motiv' end)`,
			when, user, action, mortality, sameDay)
	}
	check := func(step string, wantBy string, wantAt time.Time) {
		t.Helper()
		res := f.next(JournalInput{FarmID: f.hirbovat}, f.journal(JournalInput{FarmID: f.hirbovat}))
		var row *JournalRow
		for i := range res.Rows {
			if res.Rows[i].EntryID != nil && *res.Rows[i].EntryID == mortality {
				row = &res.Rows[i]
			}
		}
		if row == nil {
			t.Fatalf("%s: no 10.11 row", step)
		}
		if row.Corrected == nil || row.Corrected.By != wantBy || !row.Corrected.At.Equal(wantAt) {
			t.Errorf("%s: corrected = %+v, want %s at %s", step, row.Corrected, wantBy, wantAt)
		}
		read, err := entries.BuildEntryRead(t.Context(), f.d.App, entries.EntryReadInput{
			Principal: owner(), EntryID: mortality, Today: today, Now: testdb.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if c := read.Entry.Corrected; c == nil || c.By != row.Corrected.By || !c.At.Equal(row.Corrected.At.Time) {
			t.Errorf("%s: entry read corrected = %+v, Jurnal %+v", step, c, row.Corrected)
		}
	}

	audit(f.user, "create", false, at(8, 0))
	audit(maria, "update", false, at(9, 0))
	f.exec(`update entry set corrected = true, updated_by = $1, updated_at = $2 where id = $3`, maria, at(9, 0), mortality)
	check("a correction", "Maria", at(9, 0))

	// The author edits again (same_day_author); updated_by/updated_at move, the tag doesn't.
	audit(f.user, "update", true, at(10, 0))
	f.exec(`update entry set updated_by = $1, updated_at = $2 where id = $3`, f.user, at(10, 0), mortality)
	check("an author edit after the correction", "Maria", at(9, 0))

	// A second correction, then undone: the first one is the latest that stands.
	audit(maria, "update", false, at(11, 0))
	audit(maria, "undo", false, at(11, 5))
	f.exec(`update entry set updated_by = $1, updated_at = $2 where id = $3`, maria, at(11, 5), mortality)
	check("an undone correction", "Maria", at(9, 0))
}
