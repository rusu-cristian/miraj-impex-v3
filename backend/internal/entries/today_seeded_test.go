package entries_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

func getToday(t *testing.T, e weighingEnv, login, query string) (int, entries.TodayResponse) {
	t.Helper()
	w := e.do(seededUser(t, e.d.App, login), http.MethodGet, "/api/entries/today"+query, nil)
	var res entries.TodayResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, res
}

// nb is the board's text: the thousands separator (U+202F) as a plain space.
func nb(s string) string { return strings.NewReplacer("\u202f", " ", "\u00a0", " ").Replace(s) }

func ptr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return nb(*s)
}

func findGroup(t *testing.T, r entries.TodayResponse, typ string) entries.TodayGroup {
	t.Helper()
	for _, g := range r.Groups {
		if g.Type == typ {
			return g
		}
	}
	t.Fatalf("no group %s in %+v", typ, r.Groups)
	return entries.TodayGroup{}
}

// T12 criterion 3: Dr. Ceban's Introdus azi on 18.11.2026 12:00 is the S15 board.
func TestTodayVetSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	code, r := getToday(t, e, "dr.ceban", "")
	if code != 200 {
		t.Fatal(code)
	}
	if ptr(r.Sub) != "Dr. Ceban · 3 salvări, 7 înregistrări" {
		t.Errorf("sub = %s", ptr(r.Sub))
	}
	if r.Empty != nil || len(r.Groups) != 3 {
		t.Fatalf("groups = %d empty %v", len(r.Groups), r.Empty)
	}
	check := func(typ, head string, rows [][2]string, lamps []bool) {
		t.Helper()
		g := findGroup(t, r, typ)
		if len(g.Saves) != 1 || nb(g.Saves[0].Head) != head {
			t.Fatalf("%s saves = %+v, want head %q", typ, g.Saves, head)
		}
		got := g.Saves[0].Rows
		if len(got) != len(rows) {
			t.Fatalf("%s rows = %d, want %d: %+v", typ, len(got), len(rows), got)
		}
		for i, w := range rows {
			if nb(got[i].Label) != w[0] || ptr(got[i].Meta) != w[1] {
				t.Errorf("%s row %d = %q / %q, want %q / %q", typ, i, got[i].Label, ptr(got[i].Meta), w[0], w[1])
			}
			if (got[i].Lamp != nil) != lamps[i] {
				t.Errorf("%s row %d lamp = %v", typ, i, got[i].Lamp)
			}
			if !got[i].CanEdit || !got[i].CanDelete || got[i].Until != "23:59" || got[i].ModifiedAt != nil {
				t.Errorf("%s row %d flags = %+v", typ, i, got[i])
			}
		}
	}
	check(entries.TodayMortality, "Zilnic · salvat la 08:15 · ♀ −3 · ♂ 0", [][2]string{
		{"H5.1 · Mortalitate · ♀ −1 · ♂ 0", "în viață ♀ 4 263 · ♂ 342"},
		{"H5.2 · Mortalitate · ♀ −2 · ♂ 0", "în viață ♀ 4 281 · ♂ 323"},
		{"H6.1 · Mortalitate · ♀ 0 · ♂ 0", "în viață ♀ 3 542 · ♂ 124"},
		{"H6.2 · Mortalitate · ♀ 0 · ♂ 0", "în viață ♀ 475 · ♂ 5"},
	}, []bool{false, false, false, false})
	check(entries.TodayEggs, "Zilnic · salvat la 08:27 · 5 914 ouă · ouat 41,1%", [][2]string{
		{"H5 · Ouă · 3 872 ouă", "incubabile 3 415 · ouat 45,3% · ghid 57,6% · −12,3 puncte abatere"},
		{"H6 · Ouă · 2 042 ouă", "incubabile 1 893 · ouat 34,9% · ghid 57,6% · −22,7 puncte abatere"},
	}, []bool{true, true})
	g := findGroup(t, r, entries.TodayFeed)
	if h := nb(g.Saves[0].Head); h != "salvat la 08:44 · Breeder 2: 2 303,2 kg · Cocoși: 154,7 kg" {
		t.Errorf("feed head = %q", h)
	}
	row := g.Saves[0].Rows[0]
	if nb(row.Label) != "Hrană zilnică · 8 din 8 rânduri · 2 457,9 kg" || ptr(row.Meta) != "♀ 160 g · ♂ 141–144 g" {
		t.Errorf("feed row = %q / %s", row.Label, ptr(row.Meta))
	}
	for _, g := range r.Groups {
		if g.Saves[0].Rows[0].SectionID != nil && (g.Type == entries.TodayFeed) {
			t.Errorf("feed row has a sectionId")
		}
	}
}

// T12 criterion 4: the manager's sale.
func TestTodayManagerSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	_, r := getToday(t, e, "ion.rusu", "")
	if ptr(r.Sub) != "Ion Rusu · 1 salvare, 1 înregistrare" || len(r.Groups) != 1 {
		t.Fatalf("sub %s groups %+v", ptr(r.Sub), r.Groups)
	}
	g := r.Groups[0]
	s := g.Saves[0]
	if g.Type != entries.TodaySale || g.Title != "Hîrbovăț · Vânzare" || nb(s.Head) != "salvat la 13:16 · ♀ −1 831 · ♂ −289" {
		t.Errorf("group = %+v", g)
	}
	if nb(s.Rows[0].Label) != "Vânzare · H6.1, H6.2 · ♀ −1 831 · ♂ −289" || ptr(s.Rows[0].Meta) != "în viață ♀ 12 561 · ♂ 794" {
		t.Errorf("row = %+v", s.Rows[0])
	}
}

// T12 criterion 5: empty owner, 403, 400.
func TestTodayEmptyAndRefusals(t *testing.T) {
	e := newWeighingEnv(t)
	_, r := getToday(t, e, "proprietar", "")
	if len(r.Groups) != 0 || r.Sub != nil || r.Empty == nil {
		t.Errorf("owner = %+v", r)
	}
	if b, _ := json.Marshal(r.Groups); string(b) != "[]" {
		t.Errorf("groups = %s", b)
	}
	if code, _ := getToday(t, e, "observator", ""); code != http.StatusForbidden {
		t.Errorf("viewer = %d", code)
	}
	if code, _ := getToday(t, e, "dr.ceban", "?"+url.Values{"x": {"1"}}.Encode()); code != http.StatusBadRequest {
		t.Errorf("param = %d", code)
	}
}

// T12 criterion 5: the per-section delete, a weighing, and a past-date save.
func TestTodayChangesSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	vet := seededUser(t, e.d.App, "dr.ceban")
	farm := seededFarm(t, e.d.App, "hirbovat")
	_, r := getToday(t, e, "dr.ceban", "")
	g := findGroup(t, r, entries.TodayMortality)
	row := g.Saves[0].Rows[0]
	if row.SectionID == nil {
		t.Fatal("no sectionId")
	}
	w := e.do(vet, http.MethodDelete, "/api/entries/"+row.EntryID.String(), map[string]any{"sectionId": *row.SectionID})
	if w.Code/100 != 2 {
		t.Fatalf("delete = %d %s", w.Code, w.Body)
	}
	_, r = getToday(t, e, "dr.ceban", "")
	g = findGroup(t, r, entries.TodayMortality)
	if len(g.Saves[0].Rows) != 3 || nb(g.Saves[0].Head) != "Zilnic · salvat la 08:15 · ♀ −2 · ♂ 0" || g.Saves[0].Rows[0].Label != "H5.2 · Mortalitate · ♀ −2 · ♂ 0" {
		t.Errorf("after delete = %+v", g.Saves[0])
	}

	w = e.post(vet, farm, e.section(farm, "H5.1"), timex.DayOf(e.d.Clock.Now()), "F", map[string]any{"avgWeightG": 4010})
	if w.Code != http.StatusCreated {
		t.Fatalf("weighing = %d %s", w.Code, w.Body)
	}
	_, r = getToday(t, e, "dr.ceban", "")
	wg := findGroup(t, r, entries.TodayWeighing)
	if l := nb(wg.Saves[0].Rows[0].Label); l != "H5.1 ♀ · Cântărire · 4 010 g" {
		t.Errorf("weighing label = %q", l)
	}

	mgr := seededUser(t, e.d.App, "ion.rusu")
	day := timex.DayOf(e.d.Clock.Now()).AddDays(-1)
	w = e.post(mgr, farm, e.section(farm, "H5.2"), day, "F", map[string]any{"avgWeightG": 4000})
	if w.Code != http.StatusCreated {
		t.Fatalf("past weighing = %d %s", w.Code, w.Body)
	}
	_, r = getToday(t, e, "ion.rusu", "")
	wg = findGroup(t, r, entries.TodayWeighing)
	if m := ptr(wg.Saves[0].Rows[0].Meta); !strings.HasPrefix(m, "pe 17.11.2026 · ") {
		t.Errorf("meta = %q", m)
	}
}
