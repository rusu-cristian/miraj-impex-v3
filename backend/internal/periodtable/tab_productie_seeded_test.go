package periodtable

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Greutate and Producție tabs on the seed (T6 criteria 2, 4, 5). The
// binary's TestMain is seed.Main (seeded_test.go).

// tabTable builds q on the seed as the owner (every farm, prices).
func (s *seededViews) tabTable(q TableQuery) TableResponse {
	s.t.Helper()
	resp, err := Build(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true})
	if err != nil {
		s.t.Fatalf("Build(%+v): %v", q, err)
	}
	return resp
}

// lookup is one uuid from the seed.
func (s *seededViews) lookup(sql string, args ...any) uuid.UUID {
	s.t.Helper()
	var id uuid.UUID
	if err := s.d.App.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// cell1 is c[key] rounded to one decimal as text (§5.15), "null" or "absent".
func cell1(c Cells, key string) string {
	v, ok := c[key]
	switch {
	case !ok:
		return "absent"
	case v == nil:
		return "null"
	default:
		return num.Round(v.Decimal(), 1).String()
	}
}

func cells1(c Cells, keys ...string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+cell1(c, k))
	}
	return out
}

var productieKeys = []string{KeyHens, KeyEggs, KeyLayPct, KeyLayGuide, KeyLayDiff, KeyCat1Pct, KeyCat2Pct, KeyCat3Pct,
	KeyInc, KeyIncPct, KeyJos, KeyJosPct, KeyEggWeight}

// TestSeededProductie: the S4 Producție board, Hîrbovăț SAPT 56–59.
func TestSeededProductie(t *testing.T) {
	s := newSeededViews(t)
	farm := TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "productie"}
	resp := s.tabTable(farm)

	diff(t, "groups", []string{
		"gaini (oua): hens",
		"ouat (oua): egg.total egg.layPct egg.guide egg.diffPts egg.state egg.cat1Pct egg.cat2Pct egg.cat3Pct",
		"incubabile (oua): egg.inc egg.incPct", "jos (oua): egg.jos egg.josPct", "masaOu (oua): egg.weightG",
	}, groupLeaves(resp.Groups))
	diff(t, "notes", []string{"% ouat: zi = ouă ÷ găini la început de zi; săptămână și perioadă = ouă ÷ zile-găină. " +
		"Găini = la început de zi (săptămâna: la începutul ei). Stare: ±3 pct față de ghid. % Cat. 1–3 = ouăle categoriei ÷ ouă."},
		resp.Notes)

	w59, w58 := weekOf(t, resp, 59), weekOf(t, resp, 58)
	diff(t, "SAPT 59", []string{"hens=14826", "egg.total=11806", "egg.layPct=40.4", "egg.guide=57.6", "egg.diffPts=-17.2",
		"egg.cat1Pct=0.3", "egg.cat2Pct=6.2", "egg.cat3Pct=1.1", "egg.inc=10918", "egg.incPct=92.5", "egg.jos=311",
		"egg.josPct=2.6", "egg.weightG=66.1"}, cells1(w59.Cells, productieKeys...))
	diff(t, "SAPT 59 status", map[string]string{"egg.layPct": "abatere"}, w59.Status)
	d18 := dayRow(t, w59, testdb.Today)
	diff(t, "18.11", []string{"hens=14395", "egg.total=5914", "egg.layPct=41.1", "egg.diffPts=-16.5", "egg.cat1Pct=0.4",
		"egg.cat2Pct=8.9", "egg.cat3Pct=1", "egg.weightG=66.4"},
		cells1(d18.Cells, KeyHens, KeyEggs, KeyLayPct, KeyLayDiff, KeyCat1Pct, KeyCat2Pct, KeyCat3Pct, KeyEggWeight))
	diff(t, "SAPT 58", []string{"hens=25408", "egg.total=47512", "egg.layPct=30.4", "egg.guide=58.8", "egg.diffPts=-28.4",
		"egg.weightG=66.6"}, cells1(w58.Cells, KeyHens, KeyEggs, KeyLayPct, KeyLayGuide, KeyLayDiff, KeyEggWeight))
	diff(t, "foot SAPT 56–59", []string{"hens=25896", "egg.total=226472", "egg.layPct=41.6", "egg.guide=59.9", "egg.diffPts=-18.3",
		"egg.inc=221189", "egg.incPct=97.7", "egg.jos=8197", "egg.josPct=3.6", "egg.weightG=67.1"},
		cells1(resp.Totals.Cells, KeyHens, KeyEggs, KeyLayPct, KeyLayGuide, KeyLayDiff, KeyInc, KeyIncPct, KeyJos, KeyJosPct, KeyEggWeight))

	// detail=sections repeats each hall's figures on its compartments, marked
	// hall_eggs (Q5); detail=halls gives the halls themselves.
	farm.Detail = "halls"
	halls := weekOf(t, s.tabTable(farm), 58).Cells
	farm.Detail = "sections"
	secs := weekOf(t, s.tabTable(farm), 58)
	for _, sec := range []struct{ hall, code string }{{"H5", "H5.1"}, {"H5", "H5.2"}, {"H6", "H6.1"}, {"H7", "H7.2"}} {
		for _, key := range productieKeys {
			if got, want := cell(secs.Cells, key+"@"+sec.code), cell(halls, key+"@"+sec.hall); got != want || want == "absent" {
				t.Errorf("SAPT 58 %s@%s = %s, %s = %s", key, sec.code, got, sec.hall, want)
			}
		}
		if secs.Reasons["*@"+sec.code] != "hall_eggs" {
			t.Errorf("SAPT 58 reasons[*@%s] = %q", sec.code, secs.Reasons["*@"+sec.code])
		}
	}

	// The section view of H5.1 gives H5's figures and the note.
	h5 := s.tabTable(TableQuery{View: "section", SectionID: s.id("section:H5"), Tab: "productie"})
	h51 := s.tabTable(TableQuery{View: "section", SectionID: s.id("section:H5.1"), Tab: "productie"})
	diff(t, "H5.1 = H5, SAPT 59", cellsOf(weekOf(t, h5, 59).Cells, productieKeys...), cellsOf(weekOf(t, h51, 59).Cells, productieKeys...))
	diff(t, "H5.1 = H5, foot", cellsOf(h5.Totals.Cells, productieKeys...), cellsOf(h51.Totals.Cells, productieKeys...))
	diff(t, "H5.1 reasons", map[string]string{"*": "hall_eggs"}, weekOf(t, h51, 59).Reasons)
	diff(t, "H5.1 notes", append(append([]string{}, h5.Notes...), "ouăle se numără pe hală (H5)"), h51.Notes)
}

// prevEggs is one hall-day of eggs-hirbovat-prev-daily.json.
type prevEggs struct {
	AgeWeek    int      `json:"age_week"`
	TotalEggs  int      `json:"total_eggs"`
	EggWeightG *float64 `json:"avg_egg_weight_g"`
}

// TestSeededProductieSeria2025 (T6 criterion 5): the past cycle without a
// flock count. Σ eggs per SAPT agree with the register extract; the egg
// weight is egg-weighted (SAPT 65: 69,9 g); găini and % ouat are null with
// no_flock_count; no guide leaves.
func TestSeededProductieSeria2025(t *testing.T) {
	s := newSeededViews(t)
	dir, err := testdb.ExtractsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "eggs-hirbovat-prev-daily.json"))
	if err != nil {
		t.Fatal(err)
	}
	var x struct{ Rows []prevEggs }
	if err := json.Unmarshal(raw, &x); err != nil {
		t.Fatal(err)
	}
	eggs := map[int]int{}
	grams, weighed := map[int]decimal.Decimal{}, map[int]int{}
	for _, r := range x.Rows {
		eggs[r.AgeWeek] += r.TotalEggs
		if r.EggWeightG != nil {
			grams[r.AgeWeek] = grams[r.AgeWeek].Add(decimal.NewFromFloat(*r.EggWeightG).Mul(decimal.NewFromInt(int64(r.TotalEggs))))
			weighed[r.AgeWeek] += r.TotalEggs
		}
	}

	cycle := s.lookup(`select c.id from cycle c join farm f on f.id = c.farm_id join series s on s.id = c.series_id
		where f.name_key = 'hirbovat' and s.name = 'Seria 2025'`)
	q := TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), CycleID: &cycle, Tab: "productie", Period: Period{Kind: "cycle"}}
	resp := s.tabTable(q)
	diff(t, "groups", []string{
		"gaini (oua): hens", "ouat (oua): egg.total egg.layPct egg.cat1Pct egg.cat2Pct egg.cat3Pct",
		"incubabile (oua): egg.inc egg.incPct", "jos (oua): egg.jos egg.josPct", "masaOu (oua): egg.weightG",
	}, groupLeaves(resp.Groups))
	diff(t, "notes", []string{}, resp.Notes)
	if resp.More == nil || resp.More.Label != "Încarcă încă 4 săptămâni · SAPT 62–65 · 4 din 43" {
		t.Errorf("more = %+v", resp.More)
	}
	loaded := 0
	for _, w := range resp.Weeks {
		loaded += eggs[w.Sapt]
	}
	if got := cell(resp.Totals.Cells, KeyEggs); got != decimal.NewFromInt(int64(loaded)).String() {
		t.Errorf("Σ eggs SAPT 62–65 = %s, extract %d", got, loaded)
	}
	w65 := weekOf(t, resp, 65)
	if got := cell1(w65.Cells, KeyEggWeight); got != "69.9" {
		t.Errorf("SAPT 65 egg weight = %s, want 69.9", got)
	}
	diff(t, "SAPT 65 reasons", map[string]string{"hens": "no_flock_count", "egg.layPct": "no_flock_count"}, w65.Reasons)
	diff(t, "SAPT 65 null", []string{"hens=null", "egg.layPct=null"}, cellsOf(w65.Cells, KeyHens, KeyLayPct))
	diff(t, "foot reasons", map[string]string{"hens": "no_flock_count", "egg.layPct": "no_flock_count"}, resp.Totals.Reasons)

	// Every SAPT of the cycle (23–65) against the extract.
	q.FromSapt = intp(23)
	resp = s.tabTable(q)
	if len(resp.Weeks) != 43 {
		t.Fatalf("SAPT 23–65: %d weeks", len(resp.Weeks))
	}
	for _, w := range resp.Weeks {
		if got, want := cell(w.Cells, KeyEggs), decimal.NewFromInt(int64(eggs[w.Sapt])).String(); got != want {
			t.Errorf("SAPT %d eggs = %s, extract %s", w.Sapt, got, want)
		}
		if weighed[w.Sapt] == 0 {
			continue
		}
		want := num.Round(grams[w.Sapt].Div(decimal.NewFromInt(int64(weighed[w.Sapt]))), 1).String()
		if got := cell1(w.Cells, KeyEggWeight); got != want {
			t.Errorf("SAPT %d egg weight = %s, extract %s", w.Sapt, got, want)
		}
	}
	if got := cell(resp.Totals.Cells, KeyEggs); got != "4606935" {
		t.Errorf("Σ eggs of the cycle = %s, want 4 606 935", got)
	}
}
