package periodtable

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// groupLeaves are the groups as "id: leaf leaf …".
func groupLeaves(groups []Group) []string {
	var out []string
	for _, g := range groups {
		line := g.ID + " (" + g.Record + "):"
		for _, l := range g.Leaves {
			line += " " + l.ID
		}
		out = append(out, line)
	}
	return out
}

// TestProductieFarm (T6 criterion 3) on Ferma T (build_test.go): SAPT 27 =
// 17–18.11, guide lay 87 %; H2 is sold out on 18.11 with no egg entry.
func TestProductieFarm(t *testing.T) {
	f := newFarmT(t)
	resp := f.build(TableQuery{Tab: "productie"})

	diff(t, "groups", []string{
		"gaini (oua): hens",
		"ouat (oua): egg.total egg.layPct egg.guide egg.diffPts egg.state egg.cat1Pct egg.cat2Pct egg.cat3Pct",
		"incubabile (oua): egg.inc egg.incPct",
		"jos (oua): egg.jos egg.josPct",
		"masaOu (oua): egg.weightG",
	}, groupLeaves(resp.Groups))
	var labels []string
	for _, g := range resp.Groups {
		labels = append(labels, g.Label)
		for _, l := range g.Leaves {
			labels = append(labels, " "+l.Label+" "+l.Kind)
		}
	}
	diff(t, "labels", []string{
		"Găini", "  level",
		"Ouat", " ouă count", " % ouat rate", " ghid guide", " față de ghid rate", " stare status",
		" % Cat. 1 rate", " % Cat. 2 rate", " % Cat. 3 rate",
		"Incubabile", " ouă count", " % rate",
		"Jos", " ouă count", " % rate",
		"Masă ou g", "  rate",
	}, labels)
	diff(t, "notes", []string{"% ouat: zi = ouă ÷ găini la început de zi; săptămână și perioadă = ouă ÷ zile-găină. " +
		"Găini = la început de zi (săptămâna: la începutul ei). Stare: ±3 pct față de ghid. % Cat. 1–3 = ouăle categoriei ÷ ouă."},
		resp.Notes)

	keys := []string{KeyHens, KeyEggs, KeyLayPct, KeyLayGuide, KeyLayDiff, KeyLayState, KeyCat1Pct, KeyCat2Pct, KeyCat3Pct,
		KeyInc, KeyIncPct, KeyJos, KeyJosPct, KeyEggWeight}
	// SAPT 27: hens at the start of the week (17.11: 248); eggs 2 × 156 + 32
	// = 344 over 248 + 246 hen-days (H2 counts on 18.11, M2 Q1); Cat. 2, 5,
	// 7; egg weight (2 × 156 × 60 + 32 × 62) ÷ 344.
	w := resp.Weeks[0]
	diff(t, "SAPT 27", []string{"hens=248", "egg.total=344", "egg.layPct=69.6356", "egg.guide=87", "egg.diffPts=-17.3644",
		"egg.state=absent", "egg.cat1Pct=0.5814", "egg.cat2Pct=1.4535", "egg.cat3Pct=2.0349", "egg.inc=330",
		"egg.incPct=95.9302", "egg.jos=10", "egg.josPct=2.907", "egg.weightG=60.186"}, cellsOf(w.Cells, keys...))
	diff(t, "SAPT 27 status", map[string]string{"egg.layPct": "abatere"}, w.Status)
	if w.Reasons != nil {
		t.Errorf("SAPT 27 reasons = %v", w.Reasons)
	}
	// The days: hens at the start of each day.
	diff(t, "17.11", []string{"hens=248", "egg.total=188", "egg.layPct=75.8065", "egg.diffPts=-11.1935", "egg.weightG=60.3404"},
		cellsOf(w.Days[0].Cells, KeyHens, KeyEggs, KeyLayPct, KeyLayDiff, KeyEggWeight))
	diff(t, "18.11", []string{"hens=246", "egg.total=156", "egg.layPct=63.4146", "egg.cat1Pct=0.641", "egg.weightG=60"},
		cellsOf(w.Days[1].Cells, KeyHens, KeyEggs, KeyLayPct, KeyCat1Pct, KeyEggWeight))

	// The foot: hens at the start of the oldest loaded week (SAPT 24, 27.10).
	diff(t, "totals", []string{"hens=248", "egg.total=4292", "egg.layPct=75.2718", "egg.guide=83.9555", "egg.diffPts=-8.6836"},
		cellsOf(resp.Totals.Cells, KeyHens, KeyEggs, KeyLayPct, KeyLayGuide, KeyLayDiff))
	diff(t, "totals status", map[string]string{"egg.layPct": "abatere"}, resp.Totals.Status)

	// The phone rule (§7.4): a single chip that is not oua keeps găini.
	resp = f.build(TableQuery{Tab: "productie", Types: []string{"mortalitate"}})
	diff(t, "types=mortalitate", []string{"gaini (oua): hens"}, groupLeaves(resp.Groups))
	diff(t, "types=mortalitate SAPT 27", []string{"hens=248", "egg.total=absent"}, cellsOf(resp.Weeks[0].Cells, KeyHens, KeyEggs))
}

// TestProductieCompartments (Q5): a compartment shows its hall's figures,
// găini included, marked hall_eggs; a section without parent is its own
// egg unit.
func TestProductieCompartments(t *testing.T) {
	f := newFarmT(t)
	resp := f.build(TableQuery{Tab: "productie", Detail: "sections"})
	w := resp.Weeks[0]
	diff(t, "SAPT 27 sections", []string{
		"hens=248", "hens@H1.1=198", "hens@H1.2=198", "hens@H2=50",
		"egg.total@H1.1=312", "egg.total@H1.2=312", "egg.total@H2=32", "egg.layPct@H1.1=79.1878",
	}, cellsOf(w.Cells, KeyHens, KeyHens+"@H1.1", KeyHens+"@H1.2", KeyHens+"@H2",
		KeyEggs+"@H1.1", KeyEggs+"@H1.2", KeyEggs+"@H2", KeyLayPct+"@H1.1"))
	diff(t, "SAPT 27 reasons", map[string]string{"*@H1.1": "hall_eggs", "*@H1.2": "hall_eggs"}, w.Reasons)
	diff(t, "SAPT 27 status", map[string]string{"egg.layPct": "abatere", "egg.layPct@H1.1": "abatere",
		"egg.layPct@H1.2": "abatere", "egg.layPct@H2": "abatere"}, w.Status)

	h11 := f.sec["H1.1"]
	sec, err := Build(context.Background(), f.d.App, Input{
		Query: TableQuery{View: "section", SectionID: &h11, Tab: "productie"}, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms,
	})
	if err != nil {
		t.Fatal(err)
	}
	w = sec.Weeks[0]
	diff(t, "H1.1 SAPT 27", []string{"hens=198", "egg.total=312", "egg.layPct=79.1878"}, cellsOf(w.Cells, KeyHens, KeyEggs, KeyLayPct))
	diff(t, "H1.1 reasons", map[string]string{"*": "hall_eggs"}, w.Reasons)
	if n := len(sec.Notes); n != 2 || sec.Notes[1] != "ouăle se numără pe hală (H1)" {
		t.Errorf("H1.1 notes = %q", sec.Notes)
	}
}

// TestProductieGroupsWithoutGuide: no guide (a cycle without one, a past
// cycle without a flock count, the series view) leaves out ghid, față de
// ghid and stare, and the note; without the oua chip only găini remains.
func TestProductieGroupsWithoutGuide(t *testing.T) {
	tb := productieTab{}
	c := tabCtx{chips: []string{ChipMortality, ChipEggs}, noGuide: true}
	diff(t, "no guide", []string{
		"gaini (oua): hens", "ouat (oua): egg.total egg.layPct egg.cat1Pct egg.cat2Pct egg.cat3Pct",
		"incubabile (oua): egg.inc egg.incPct", "jos (oua): egg.jos egg.josPct", "masaOu (oua): egg.weightG",
	}, groupLeaves(tb.groups(c)))
	diff(t, "no guide notes", []string{}, tb.notes(c))
	c.chips = []string{ChipMortality}
	diff(t, "no eggs in the period", []string{"gaini (oua): hens"}, groupLeaves(tb.groups(c)))
}

// TestProductieLegacyCells: a past cycle without a flock count has găini
// and % ouat null with "no_flock_count"; the register's eggs stay.
func TestProductieLegacyCells(t *testing.T) {
	tb := productieTab{}
	c := tabCtx{variant: variantLegacy, chips: []string{ChipEggs}, noGuide: true}
	w := newCellWriter(leafSet(tb.groups(c)))
	var a acc
	a.add(ScopeDay{DayFigures: calc.DayFigures{Date: day(time.March, 2), Eggs: 200, Hatching: 190, Floor: 4, Cat1: 1, Cat2: 5, Cat3: 4,
		EggGrams: decimal.NewFromInt(200 * 65), WeighedEggs: 200}, EggRows: 1})
	tb.cells(w, a, rowCtx{tabCtx: c, kind: rowWeek, sapt: 30})
	cells, status, reasons := w.done()
	diff(t, "legacy", []string{"hens=null", "egg.total=200", "egg.layPct=null", "egg.guide=absent", "egg.incPct=95",
		"egg.cat2Pct=2.5", "egg.weightG=65"}, cellsOf(cells, KeyHens, KeyEggs, KeyLayPct, KeyLayGuide, KeyIncPct, KeyCat2Pct, KeyEggWeight))
	diff(t, "legacy reasons", map[string]string{"hens": "no_flock_count", "egg.layPct": "no_flock_count"}, reasons)
	if status != nil {
		t.Errorf("status = %v", status)
	}

	// A row without an egg entry has its egg cells null.
	w = newCellWriter(leafSet(tb.groups(c)))
	tb.cells(w, acc{}, rowCtx{tabCtx: c, kind: rowDay, sapt: 30})
	cells, _, _ = w.done()
	diff(t, "no egg entry", []string{"egg.total=null", "egg.cat1Pct=null", "egg.weightG=null"},
		cellsOf(cells, KeyEggs, KeyCat1Pct, KeyEggWeight))
}
