package farms_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// seededSection is the id of the section code of the farm with name_key.
func seededSection(t *testing.T, d dbq.DBTX, farmKey, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := d.QueryRow(t.Context(), `select s.id from section s join farm f on f.id = s.farm_id
		where f.name_key = $1 and s.code = $2`, farmKey, code).Scan(&id)
	if err != nil {
		t.Fatalf("section %s %s: %v", farmKey, code, err)
	}
	return id
}

func seededFarm(t *testing.T, d dbq.DBTX, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := d.QueryRow(t.Context(), `select id from farm where name_key = $1`, key).Scan(&id); err != nil {
		t.Fatalf("farm %s: %v", key, err)
	}
	return id
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func contains(t *testing.T, name, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("%s lacks %s\n%s", name, p, got)
		}
	}
}

// TestSectionPageSeeded (criterion 1): the S5 headers on the seed, 18.11.2026.
func TestSectionPageSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	owner := seededPrincipal(t, d.App, "proprietar")
	page := func(p auth.Principal, farmKey, code string) string {
		t.Helper()
		res, err := farms.BuildSectionPage(t.Context(), d.App, farms.SectionInput{
			Principal: p, SectionID: seededSection(t, d.App, farmKey, code), Today: testdb.Today, Now: testdb.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return toJSON(t, res)
	}
	h5 := page(owner, "hirbovat", "H5")
	contains(t, "H5", h5,
		`"name":"Hîrbovăț","type":"laying","guide":{"id":`, `"name":"Ross 308 ouat"}}`,
		`"code":"H5","kind":"hall","hall":null,"compartments":[{"id":"`+seededSection(t, d.App, "hirbovat", "H5.1").String()+`","code":"H5.1"},`+
			`{"id":"`+seededSection(t, d.App, "hirbovat", "H5.2").String()+`","code":"H5.2"}],"retired":false}`,
		`"series":"Seria 2026","startDate":"2026-02-22","endDate":null,"saptStart":20,"saptToday":59,`,
		`"alive":{"F":8544,"M":665},"cycles":[{"id":`,
		`"label":"22.02.2026–azi · SAPT 20–59","open":true}`,
		`"actions":{"move":true,"sell":true,"newCycle":false,"changeGuide":false},"tabs":["rezumat","pasari","hrana","greutate","productie"]`,
	)
	contains(t, "H5.1", page(owner, "hirbovat", "H5.1"),
		`"code":"H5.1","kind":"compartment","hall":{"id":"`+seededSection(t, d.App, "hirbovat", "H5").String()+`","code":"H5"},"compartments":[],`,
		`"alive":{"F":4263,"M":342}`,
	)
	contains(t, "H7", page(owner, "hirbovat", "H7"),
		`"code":"H7","kind":"hall"`,
		`"alive":{"F":0,"M":0},"emptySince":"2026-11-14",`,
		`"actions":{"move":true,"sell":false,"newCycle":false,"changeGuide":false}`,
	)
	h1 := page(owner, "telita", "H1")
	contains(t, "Telița H1", h1,
		`"code":"H1","kind":"section","hall":null,"compartments":[]`,
		`"series":"Seria 2026","startDate":"2025-10-07","endDate":"2026-02-28",`,
		`"tabs":["rezumat","pasari","hrana","greutate"]`,
	)
	contains(t, "viewer H5", page(seededPrincipal(t, d.App, "observator"), "hirbovat", "H5"),
		`"actions":{"move":false,"sell":false,"newCycle":false,"changeGuide":false}`)
}

// TestSectionSummarySeeded (criterion 2): H5's summary on the seed and the
// compartment H5.1 showing its hall's eggs.
func TestSectionSummarySeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	owner := seededPrincipal(t, d.App, "proprietar")
	summary := func(code string) farms.SummaryResponse {
		t.Helper()
		res, err := farms.BuildSectionSummary(ctx, d.App, farms.SectionInput{
			Principal: owner, SectionID: seededSection(t, d.App, "hirbovat", code), Today: testdb.Today, Now: testdb.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	h5 := summary("H5")
	got := toJSON(t, h5)
	contains(t, "H5", got,
		// H5's own week: SAPT 59 44,7 % vs 57,6.
		`"readout":{"kind":"lay","label":"SAPT 59 · efectiv 44,7% · ghid 57,6% · −12,9 pct","value":44.657,"guide":57.6,"status":"abatere","series":[{"sapt":20,`,
		// T2's H5 figures: base 9 000 · 996, deaths 456 · 331 → 5,07 · 33,23 %.
		`{"id":"alive","F":8544,"M":665,"arrivals":{"F":9000,"M":996},"sold":{"F":0,"M":0}}`,
		`{"id":"cumMortality","F":5.0667,"M":33.2329,"guideF":7.25,"status":"in_norma","note":"(ghid din intrarea în ouat)","deaths":{"F":456,"M":331}}`,
		`{"id":"feedToday","F":159.9977,"M":143.4586,"guideF":157,"guideM":156,"status":"in_norma"}`,
		// Golden 14: H5 45,3 % vs 57,6 → −12,3 pct.
		`{"id":"layToday","value":45.3024,"guide":57.6,"diffPts":-12.2976,"status":"abatere","eggs":3872,"halls":1}]`,
		`"tiles":[],"alerts":[{"kind":"lay"`,
	)
	if strings.Contains(got, `"feedDaysLeft"`) {
		t.Errorf("a section has no feed days left: %s", got)
	}
	if n := len(h5.Latest); n == 0 || n > farms.LatestRows {
		t.Errorf("H5 latest: %d rows", n)
	}
	for _, r := range h5.Latest {
		if !slices.ContainsFunc(r.Sections, func(c string) bool { return c == "H5" || strings.HasPrefix(c, "H5.") }) {
			t.Errorf("H5 latest row %q touches %v", r.Summary, r.Sections)
		}
	}

	// H5.1 shows its hall's lay, named.
	h51 := summary("H5.1")
	if h51.Readout == nil || h51.Readout.Label != h5.Readout.Label || h51.Readout.Hall != "H5" {
		t.Errorf("H5.1 readout = %+v, want H5's with hall H5", h51.Readout)
	}
	lay := func(res farms.SummaryResponse) farms.LayTodayStat {
		for _, st := range res.Stats {
			if l, ok := st.(farms.LayTodayStat); ok {
				return l
			}
		}
		t.Fatal("no layToday")
		return farms.LayTodayStat{}
	}
	h5Lay, h51Lay := lay(h5), lay(h51)
	if h51Lay.Hall != "H5" || toJSON(t, h51Lay.Value) != toJSON(t, h5Lay.Value) || h51Lay.Eggs != h5Lay.Eggs {
		t.Errorf("H5.1 layToday = %+v, want H5's %+v with hall H5", h51Lay, h5Lay)
	}
}

// TestScopeReadersSeeded (criterion 5): on the seed the scope readers agree
// with the leaf query's scope rollup (T2) for every Hîrbovăț hall and
// compartment, and with the farm readers on the farm.
func TestScopeReadersSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	farm := seededFarm(t, d.App, "hirbovat")
	start := timex.MustDay(2026, 2, 22)
	ld, err := periodtable.ReadLeafDays(ctx, d.App, periodtable.LeafQuery{
		Windows: []periodtable.FarmWindow{{FarmID: farm, From: start, To: testdb.Today}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := d.App.Query(ctx, `select s.id, s.code, s.parent_id is not null,
		exists (select 1 from section c where c.parent_id = s.id) from section s where s.farm_id = $1`, farm)
	if err != nil {
		t.Fatal(err)
	}
	type sec struct {
		id                   uuid.UUID
		code                 string
		compartment, hasKids bool
	}
	var secs []sec
	for rows.Next() {
		var s sec
		if err := rows.Scan(&s.id, &s.code, &s.compartment, &s.hasKids); err != nil {
			t.Fatal(err)
		}
		secs = append(secs, s)
	}
	if rows.Err() != nil || len(secs) < 9 {
		t.Fatalf("sections %d, %v", len(secs), rows.Err())
	}
	for _, s := range secs {
		kind := periodtable.KindSection
		switch {
		case s.hasKids:
			kind = periodtable.KindHall
		case s.compartment:
			kind = periodtable.KindCompartment
		}
		days := periodtable.Rollup(ld, periodtable.LeafScope{Kind: kind, ID: s.id, Code: s.code})
		last := days[len(days)-1]
		id := s.id
		scope := calc.Scope{FarmID: farm, SectionID: &id}
		base, err := calc.ScopeBase(ctx, d.App, scope, start, testdb.Today)
		if err != nil {
			t.Fatal(err)
		}
		rem, err := calc.ScopeRemovals(ctx, d.App, scope, start, testdb.Today)
		if err != nil {
			t.Fatal(err)
		}
		if base != last.Base || rem.Deaths != last.CumDeaths {
			t.Errorf("%s: base %+v deaths %+v, rollup %+v %+v", s.code, base, rem.Deaths, last.Base, last.CumDeaths)
		}
	}
	scope := calc.Scope{FarmID: farm}
	base, err := calc.ScopeBase(ctx, d.App, scope, start, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	farmBase, err := calc.FarmBase(ctx, d.App, farm, start, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	rem, err := calc.ScopeRemovals(ctx, d.App, scope, start, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	farmRem, err := calc.FarmRemovals(ctx, d.App, farm, start, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	if base != farmBase || rem != farmRem || base != (calc.PerSex[int]{F: 26883, M: 3024}) {
		t.Errorf("farm: scope %+v %+v, farm readers %+v %+v (golden 9 base 26 883 · 3 024)", base, rem, farmBase, farmRem)
	}
}

// TestGrowthReadoutSeeded (criterion 3, Q13): Telița's readout is its last
// weighing day, bird-weighted over H1, H2, H3 and H6 (24.02.2026: 2 530,7 g
// vs the SAPT 20 guide 2 370 → +6,8 %, abatere); the weight stat stays H1's
// 2 553 g (first in hall order).
func TestGrowthReadoutSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	res, err := farms.BuildSummary(t.Context(), d.App, farms.Input{
		FarmID: seededFarm(t, d.App, "telita"), Today: testdb.Today, Now: testdb.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	r := res.Readout
	if r == nil || len(r.Series) == 0 {
		t.Fatalf("readout = %+v", r)
	}
	last := r.Series[len(r.Series)-1]
	if r.Label != "SAPT 21 · efectiv 2 531 g · ghid 2 370 g · +6,8%" || r.Status == nil || *r.Status != calc.Abatere ||
		last.Sapt != 21 || last.Date == nil || last.Date.String() != "2026-02-24" ||
		toJSON(t, last.Value) != toJSON(t, r.Value) || !strings.HasPrefix(toJSON(t, r.Value), "2530.7") {
		t.Errorf("readout = %s", toJSON(t, r))
	}
	for i := 1; i < len(r.Series); i++ {
		if !r.Series[i-1].Date.Before(*r.Series[i].Date) {
			t.Errorf("series not by date at %d: %s", i, toJSON(t, r.Series))
		}
	}
	contains(t, "Telița summary", toJSON(t, res), `{"id":"weight","F":2553,`, `"at":"2026-02-24","section":"H1"}`)
	// One point per weighing day: weekly section rows SAPT 2–21.
	if len(r.Series) != 20 || r.Series[0].Sapt != 2 {
		t.Errorf("series: %d points from SAPT %d, want 20 from SAPT 2", len(r.Series), r.Series[0].Sapt)
	}
}

// TestLatestSeeded (criterion 4): the Hîrbovăț summary's latest records are
// the Jurnal's page 1 for the owner (the 15 rows of the plan's oracle);
// Seria 2025's are its two cycle marks.
func TestLatestSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm := seededFarm(t, d.App, "hirbovat")
	owner := seededPrincipal(t, d.App, "proprietar")
	res, err := farms.BuildSummary(t.Context(), d.App, farms.Input{Principal: owner, FarmID: farm, Today: testdb.Today, Now: testdb.Now()})
	if err != nil {
		t.Fatal(err)
	}
	page := seededJournal(t, d.App, farms.JournalInput{FarmID: farm, Principal: owner})
	if len(res.Latest) != farms.LatestRows || toJSON(t, res.Latest) != toJSON(t, page.Rows) {
		t.Errorf("latest (%d rows) is not the Jurnal page 1 (%d rows)", len(res.Latest), len(page.Rows))
	}
	var lines []string
	for _, r := range res.Latest {
		lines = append(lines, seededLine(r))
	}
	if lines[0] != "2026-11-18 13:16 Ion Rusu · Vânzare · H6.1, H6.2 · F -1831 · M -289" {
		t.Errorf("first latest row %q", lines[0])
	}

	_, c25 := seria2025(t, d.App)
	res, err = farms.BuildSummary(t.Context(), d.App, farms.Input{Principal: owner, FarmID: farm, CycleID: &c25.ID, Today: testdb.Today, Now: testdb.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var marks []string
	for _, r := range res.Latest {
		marks = append(marks, r.Kind+" "+r.CycleMark+" "+r.Summary)
	}
	if want := []string{"cycle end Ciclu încheiat · Seria 2025", "cycle start Ciclu început · Seria 2025"}; !slices.Equal(marks, want) {
		t.Errorf("Seria 2025 latest = %q, want %q", marks, want)
	}
}
