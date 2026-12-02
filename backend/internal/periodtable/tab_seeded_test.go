package periodtable

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The plumbing on the seed (T3 criteria 4–6) with the test-double tab
// (tab_test.go). The binary's TestMain is seed.Main (seeded_test.go), so an
// in-package test can take testdb.NewSeeded.

type seededViews struct {
	t   *testing.T
	d   *testdb.DB
	ids map[string]uuid.UUID
}

func newSeededViews(t *testing.T) *seededViews {
	t.Helper()
	s := &seededViews{t: t, d: testdb.NewSeeded(t), ids: map[string]uuid.UUID{}}
	rows, err := s.d.App.Query(context.Background(), `
		select 'farm:' || name_key, id from farm
		union all select 'series:' || name, id from series
		union all select 'section:' || s.code, s.id from section s join farm f on f.id = s.farm_id where f.name_key = 'hirbovat'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var id uuid.UUID
		if err := rows.Scan(&k, &id); err != nil {
			t.Fatal(err)
		}
		s.ids[k] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *seededViews) id(key string) *uuid.UUID {
	s.t.Helper()
	id, ok := s.ids[key]
	if !ok {
		s.t.Fatalf("no %s in the seed", key)
	}
	return &id
}

func (s *seededViews) table(q TableQuery) TableResponse {
	s.t.Helper()
	q.Tab = tabDoubleName
	resp, err := Build(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms})
	if err != nil {
		s.t.Fatalf("Build(%+v): %v", q, err)
	}
	return resp
}

func TestSeededDetailGroups(t *testing.T) {
	s := newSeededViews(t)
	farm := TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Detail: "halls"}

	resp := s.table(farm)
	var heads []string
	for _, g := range resp.Groups {
		if g.Record == ChipEggs {
			continue
		}
		since := ""
		if g.EmptySince != nil {
			since = " " + g.EmptySince.String()
		}
		heads = append(heads, g.ID+" "+g.Label+since)
	}
	diff(t, "halls", []string{"t T", "t@H5 H5", "t@H6 H6", "t@H7 H7 2026-11-14"}, heads)
	w59, w58 := resp.Weeks[0], resp.Weeks[1]
	diff(t, "SAPT 59", []string{"t.alive.F=12561", "t.alive.M=794", "t.alive.F@H5=8544", "t.alive.M@H5=665",
		"t.alive.F@H6=4017", "t.alive.M@H6=129", "t.alive.F@H7=absent"},
		cellsOf(w59.Cells, "t.alive.F", "t.alive.M", "t.alive.F@H5", "t.alive.M@H5", "t.alive.F@H6", "t.alive.M@H6", "t.alive.F@H7"))
	if w59.Reasons["*@H7"] != "empty_since:2026-11-14" {
		t.Errorf("SAPT 59 reasons = %v", w59.Reasons)
	}
	if w58.Sapt != 58 || cell(w58.Cells, "t.alive.F@H7") != "null" || w58.Reasons["t.alive.F@H7"] != "empty_since:2026-11-14" {
		t.Errorf("SAPT 58 H7 = %s, reasons %v", cell(w58.Cells, "t.alive.F@H7"), w58.Reasons)
	}
	if cell(w58.Cells, "t.sold@H7") != "8996" { // 8 357 ♀ + 639 ♂: the week's counts keep their sums
		t.Errorf("SAPT 58 sold H7 = %s", cell(w58.Cells, "t.sold@H7"))
	}

	farm.Detail = "sections"
	resp = s.table(farm)
	heads = nil
	for _, g := range resp.Groups {
		if g.Record != ChipEggs && g.ID != "t" {
			heads = append(heads, g.Label+" "+strings.Split(g.Leaves[0].Label, "|")[1])
		}
	}
	diff(t, "six compartments", []string{"H5.1 compartment", "H5.2 compartment", "H6.1 compartment", "H6.2 compartment",
		"H7.1 compartment", "H7.2 compartment"}, heads)
	if r := resp.Weeks[1].Reasons; r["*@H5.1"] != "hall_eggs" || r["*@H7.2"] != "hall_eggs" {
		t.Errorf("SAPT 58 reasons = %v", r)
	}
}

func TestSeededSectionView(t *testing.T) {
	s := newSeededViews(t)
	resp := s.table(TableQuery{View: "section", SectionID: s.id("section:H5")})
	if resp.Scope.Label != "H5" || *resp.Scope.FarmID != *s.id("farm:hirbovat") || resp.Period.WeeksTotal != 40 {
		t.Errorf("scope %+v, period %+v", resp.Scope, resp.Period)
	}
	diff(t, "H5 SAPT 59", []string{"t.alive.F=8544", "t.alive.M=665"}, cellsOf(resp.Weeks[0].Cells, "t.alive.F", "t.alive.M"))

	h5 := resp.Weeks[1].Cells["e.eggs"]
	resp = s.table(TableQuery{View: "section", SectionID: s.id("section:H5.1")})
	diff(t, "H5.1 notes", []string{"double section", "ouăle se numără pe hală (H5)"}, resp.Notes)
	if w := resp.Weeks[1]; w.Reasons["*"] != "hall_eggs" || h5 == nil || cell(w.Cells, "e.eggs") != h5.String() {
		t.Errorf("H5.1 SAPT 58: eggs %s (H5 %v), reasons %v", cell(w.Cells, "e.eggs"), h5, w.Reasons)
	}
	if strings.Contains(strings.Join(resp.Chips, ","), "vanzare") {
		t.Errorf("H5.1 chips %v: H5 had no sale in the cycle", resp.Chips)
	}
}

func TestSeededSeriesView(t *testing.T) {
	s := newSeededViews(t)
	series := TableQuery{View: "series", SeriesID: s.id("series:Seria 2026")}
	resp := s.table(series)
	if resp.Period.WeeksTotal != 59 || resp.Period.SaptFrom != 1 || resp.Period.From.String() != "2025-10-07" {
		t.Errorf("period = %+v", resp.Period)
	}
	if resp.More == nil || resp.More.Label != "Încarcă încă 4 săptămâni · SAPT 56–59 · 4 din 59" {
		t.Errorf("more = %+v", resp.More)
	}
	w := resp.Weeks[0]
	diff(t, "SAPT 59", []string{"t.alive.F=12561", "t.alive.M=794", "t.base.F=28080", "t.base.M=3510", "t.cum.F=2225", "t.cum.M=1287"},
		cellsOf(w.Cells, "t.alive.F", "t.alive.M", "t.base.F", "t.base.M", "t.cum.F", "t.cum.M"))
	if w.Farm != "Hîrbovăț" || resp.Totals.Farm != "Hîrbovăț" {
		t.Errorf("farm column %q, totals %q", w.Farm, resp.Totals.Farm)
	}

	series.Before, series.FromSapt = intp(56), intp(1)
	resp = s.table(series)
	if resp.Start == nil || resp.Start.Label != "Începutul seriei · SAPT 1" || resp.More != nil {
		t.Errorf("start %+v, more %+v", resp.Start, resp.More)
	}
	w20, w21 := weekOf(t, resp, 20), weekOf(t, resp, 21)
	diff(t, "farm column", []string{"Telița", "Telița · Hîrbovăț", "Telița · Hîrbovăț", "Hîrbovăț", "Telița · Hîrbovăț"},
		[]string{weekOf(t, resp, 19).Farm, w20.Farm, w21.Farm, weekOf(t, resp, 22).Farm, resp.Totals.Farm})
	diff(t, "SAPT 21", []string{"t.alive.F=26877", "t.alive.M=2961"}, cellsOf(w21.Cells, "t.alive.F", "t.alive.M"))

	resp = s.table(TableQuery{View: "series", SeriesID: s.id("series:Seria 2025")})
	if resp.More == nil || resp.More.Label != "Încarcă încă 4 săptămâni · SAPT 62–65 · 4 din 43" {
		t.Errorf("Seria 2025 more = %+v", resp.More)
	}
	if ctx := resp.Groups[0].Leaves[0].Label; !strings.Contains(ctx, "series|series|") || !strings.Contains(ctx, "variant=2") {
		t.Errorf("Seria 2025 tab context %q, want the legacy variant", ctx)
	}
}
