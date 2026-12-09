package periodtable_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

func prodBuild(t *testing.T, d *testdb.DB, q periodtable.TableQuery) periodtable.TableResponse {
	t.Helper()
	q.View = "report-production"
	resp, err := periodtable.Build(t.Context(), d.App, periodtable.Input{
		Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// prodCell is a cell at the board's precision ("–" for null, "absent").
func prodCell(c periodtable.Cells, key string, places int32) string {
	v, ok := c[key]
	switch {
	case !ok:
		return "absent"
	case v == nil:
		return "–"
	}
	return num.Round(v.Decimal(), places).StringFixed(places)
}

// TestReportProductionSeeded (M9 T5): page 1 of Hîrbovăț's Producție report
// against the S14 board and goldens 20 and 24, the hall rows, the label of
// the emptied H7, and the all-weeks load (Verify 4).
func TestReportProductionSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm := hirbovat(t, d)
	resp := prodBuild(t, d, periodtable.TableQuery{FarmID: &farm})
	if resp.Scope.View != "report-production" || len(resp.Weeks) != 4 || resp.Loaded.SaptFrom != 56 || resp.Loaded.SaptTo != 59 {
		t.Fatalf("scope %q, %d weeks, loaded %+v", resp.Scope.View, len(resp.Weeks), resp.Loaded)
	}
	if resp.More == nil || resp.More.Label != "Încarcă încă 4 săptămâni · SAPT 56–59 · 4 din 40" {
		t.Errorf("more = %+v", resp.More)
	}
	line := func(c periodtable.Cells) string {
		return fmt.Sprintf("%s · %s · %s · %s · %s · inc %s (%s) · jos %s (%s) · g %s · mort %s/%s · sold %s/%s · feed %s/%s",
			prodCell(c, "hens", 0), prodCell(c, "egg.total", 0), prodCell(c, "egg.layPct", 1), prodCell(c, "egg.guide", 1),
			prodCell(c, "egg.diffPts", 1), prodCell(c, "egg.inc", 0), prodCell(c, "egg.incPct", 1),
			prodCell(c, "egg.jos", 0), prodCell(c, "egg.josPct", 1), prodCell(c, "egg.weightG", 1),
			prodCell(c, "mortality.F", 0), prodCell(c, "mortality.M", 0), prodCell(c, "sold.F", 0), prodCell(c, "sold.M", 0),
			prodCell(c, "feed.g.F", 1), prodCell(c, "feed.g.guide.F", 0))
	}
	weeks := map[int]periodtable.WeekRow{}
	for _, w := range resp.Weeks {
		weeks[w.Sapt] = w
	}
	w59, w58 := weeks[59], weeks[58]
	want59 := "14826 · 11806 · 40.4 · 57.6 · -17.2 · inc 10918 (92.5) · jos 311 (2.6) · g 66.1 · mort 10/0 · sold 2255/433 · feed 160.0/157"
	if got := line(w59.Cells); got != want59 {
		t.Errorf("SAPT 59\n got %s\nwant %s", got, want59)
	}
	if w59.Status["egg.layPct"] != "abatere" || prodCell(w59.Cells, "egg.cat1Pct", 1) != "0.3" ||
		prodCell(w59.Cells, "egg.cat2Pct", 1) != "6.2" || prodCell(w59.Cells, "egg.cat3Pct", 1) != "1.1" {
		t.Errorf("SAPT 59 status %v, cat %v", w59.Status, w59.Cells)
	}
	want58 := "25408 · 47512 · 30.4 · 58.8 · -28.4 · inc 45745 (96.3) · jos 1221 (2.6) · g 66.6 · mort 36/8 · sold 10546/749 · feed 155.9/158"
	if got := line(w58.Cells); got != want58 {
		t.Errorf("SAPT 58\n got %s\nwant %s", got, want58)
	}
	if len(w59.Days) != 2 || len(w58.Days) != 7 {
		t.Errorf("days: SAPT 59 %d, SAPT 58 %d", len(w59.Days), len(w58.Days))
	}
	for _, h := range w59.Halls {
		switch h.Code {
		case "H5":
			if got := prodCell(h.Cells, "hens", 0) + " · " + prodCell(h.Cells, "egg.total", 0) + " · " + prodCell(h.Cells, "egg.layPct", 1); got != "8550 · 7635 · 44.7" {
				t.Errorf("H5 = %s", got)
			}
		case "H6":
			if got := prodCell(h.Cells, "hens", 0) + " · " + prodCell(h.Cells, "egg.total", 0) + " · " + prodCell(h.Cells, "egg.layPct", 1); got != "6276 · 4171 · 34.4" {
				t.Errorf("H6 = %s", got)
			}
		case "H7":
			if h.Label != "goală din 14.11.2026 · H7.1, H7.2" || len(h.Cells) != 0 || h.Reasons["*"] != "empty_since:2026-11-14" {
				t.Errorf("H7 = %q %v %v", h.Label, h.Cells, h.Reasons)
			}
		}
	}
	if len(w59.Halls) != 3 || len(w59.Halls[0].Days) != 0 {
		t.Errorf("halls %d", len(w59.Halls))
	}
	if resp.Totals.Label != "Total SAPT 56–59" {
		t.Errorf("totals label %q", resp.Totals.Label)
	}
	wantTot := "25896 · 226472 · 41.6 · 59.9"
	c := resp.Totals.Cells
	if got := fmt.Sprintf("%s · %s · %s · %s", prodCell(c, "hens", 0), prodCell(c, "egg.total", 0), prodCell(c, "egg.layPct", 1), prodCell(c, "egg.guide", 1)); got != wantTot {
		t.Errorf("totals = %s, want %s", got, wantTot)
	}
	if got := prodCell(c, "mortality.F", 0) + "/" + prodCell(c, "mortality.M", 0) + " " + prodCell(c, "feed.g.F", 1) + "/" + prodCell(c, "feed.g.guide.F", 0) +
		" " + prodCell(c, "sold.F", 0) + "/" + prodCell(c, "sold.M", 0); got != "534/77 148.5/158 12801/1182" {
		t.Errorf("totals = %s", got)
	}
	for _, key := range []string{"feed.g.M", "feed.kg.F", "alive.F"} {
		for _, g := range resp.Groups {
			for _, l := range g.Leaves {
				if l.ID == key {
					t.Errorf("leaf %s should not be a column", key)
				}
			}
		}
	}

	// grain=week has no day rows.
	if r := prodBuild(t, d, periodtable.TableQuery{FarmID: &farm, Grain: "week"}); len(r.Weeks[0].Days) != 0 {
		t.Errorf("grain week has %d day rows", len(r.Weeks[0].Days))
	}

	// FromSapt = period.SaptFrom returns every week of the period (Verify 4).
	from := resp.Period.SaptFrom
	all := prodBuild(t, d, periodtable.TableQuery{FarmID: &farm, FromSapt: &from, Period: periodtable.Period{Kind: "cycle"}})
	if len(all.Weeks) != 40 || all.More != nil || all.Loaded.Weeks != 40 {
		t.Errorf("all weeks: %d weeks, more %+v", len(all.Weeks), all.More)
	}
}

// TestReportProductionSeria2025 (M9 T5): a past cycle without a flock count
// drops Găini, % ouat, ghid and Hrană, and an emptying-only day has no
// mortality.
func TestReportProductionSeria2025(t *testing.T) {
	d := testdb.NewSeeded(t)
	farm := hirbovat(t, d)
	var cycle uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select c.id from cycle c join farm f on f.id = c.farm_id join series s on s.id = c.series_id
		where f.name_key = 'hirbovat' and s.name = 'Seria 2025'`).Scan(&cycle); err != nil {
		t.Fatal(err)
	}
	resp := prodBuild(t, d, periodtable.TableQuery{FarmID: &farm, CycleID: &cycle, Period: periodtable.Period{Kind: "cycle"}})
	for _, g := range resp.Groups {
		for _, l := range g.Leaves {
			switch l.ID {
			case "hens", "egg.layPct", "egg.guide", "egg.diffPts", "egg.state", "feed.g.F", "feed.g.guide.F":
				t.Errorf("leaf %s on a cycle without a flock count", l.ID)
			}
		}
	}
	var w65 periodtable.WeekRow
	emptying := 0
	for _, w := range resp.Weeks {
		if w.Sapt == 65 {
			w65 = w
		}
		for _, day := range w.Days {
			if day.Reasons["mortality.F"] == "emptying" {
				emptying++
				if day.Cells["mortality.F"] != nil {
					t.Errorf("%s: emptying day has a mortality value", day.Date)
				}
			}
		}
	}
	if got := prodCell(w65.Cells, "egg.total", 0); got != "5974" {
		t.Errorf("SAPT 65 eggs = %s", got)
	}
	if emptying == 0 {
		t.Error("no emptying-only day with the reason")
	}
	if resp.Totals.Label != "Total SAPT 62–65" || prodCell(resp.Totals.Cells, "egg.total", 0) != "188223" {
		t.Errorf("totals %q eggs %s", resp.Totals.Label, prodCell(resp.Totals.Cells, "egg.total", 0))
	}
}
