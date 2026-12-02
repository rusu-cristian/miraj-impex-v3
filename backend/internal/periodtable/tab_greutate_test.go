package periodtable

import (
	"testing"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// weighFarmT is Ferma T (build_test.go) with the guide's ♀ weight at the end
// of SAPT 24 (1 900 g) and three more weighings in SAPT 25 (03–09.11),
// beside its 05.11 H1.1 ♀ 2 000 g (no CV, no uniformity):
//
//	05.11 H2 ♀ 1 900 g, CV 10, unif. 70;
//	06.11 H1.2 ♀ 2 100 g, CV 8, unif. 80; ♂ 2 600 g, CV 9, unif. 75.
//
// Alive at the end of those days: H1.1 ♀ 98, H1.2 ♀ 100 ♂ 10, H2 ♀ 50.
func weighFarmT(t *testing.T) *farmT {
	t.Helper()
	f := newFarmT(t)
	f.exec(`update guide_week set body_weight_g = 1900 where guide_id = $1 and week = 24 and sex = 'F'`, f.guide)
	e := f.entry("weighing")
	f.exec(`insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g, cv_pct, uniformity_pct)
		values ($1, $2, $3, '2026-11-05', 'F', 1900, 10, 70),
		       ($1, $2, $4, '2026-11-06', 'F', 2100, 8, 80),
		       ($1, $2, $4, '2026-11-06', 'M', 2600, 9, 75)`, e, f.farm, f.sec["H2"], f.sec["H1.2"])
	return f
}

func dayRow(t *testing.T, w WeekRow, d timex.Day) DayRow {
	t.Helper()
	for _, r := range w.Days {
		if r.Date == d {
			return r
		}
	}
	t.Fatalf("no day %s in SAPT %d", d, w.Sapt)
	return DayRow{}
}

var weightKeyList = []string{KeyWeightF, KeyWeightGuideF, KeyWeightDiffF, KeyWeightCVF, KeyWeightUnifF,
	KeyWeightM, KeyWeightGuideM, KeyWeightDiffM, KeyWeightCVM, KeyWeightUnifM}

// TestGreutateFarm (T6 criterion 1): bird-weighted figures per row, the
// guide of SAPT − 1, no_weighing and no_guide, null totals.
func TestGreutateFarm(t *testing.T) {
	f := weighFarmT(t)
	resp := f.build(TableQuery{Tab: "greutate"})

	diff(t, "groups", []string{"cantarire (cantarire): weight.F weight.guide.F weight.diffPct.F weight.cv.F weight.unif.F " +
		"weight.M weight.guide.M weight.diffPct.M weight.cv.M weight.unif.M"}, groupLeaves(resp.Groups))
	var labels []string
	for _, l := range resp.Groups[0].Leaves {
		labels = append(labels, l.Label+" "+l.Kind)
	}
	diff(t, "labels", []string{"♀ medie g level", "♀ ghid guide", "♀ față de ghid rate", "♀ CV % rate", "♀ unif. % rate",
		"♂ medie g level", "♂ ghid guide", "♂ față de ghid rate", "♂ CV % rate", "♂ unif. % rate"}, labels)
	if resp.Groups[0].Label != "Cântărire" {
		t.Errorf("group label %q", resp.Groups[0].Label)
	}
	diff(t, "notes", []string{}, resp.Notes)

	// SAPT 25: ♀ (2 000 × 98 + 1 900 × 50 + 2 100 × 100) ÷ 248; CV and
	// uniformity over the weighings that have one, (8 × 100 + 10 × 50) ÷ 150
	// and (80 × 100 + 70 × 50) ÷ 150; guide SAPT 24 1 900 g → +6,3 %, above
	// tolerance.weight_pct 5. ♂ has no guide weight.
	w := weekOf(t, resp, 25)
	diff(t, "SAPT 25", []string{"weight.F=2020.1613", "weight.guide.F=1900", "weight.diffPct.F=6.3243", "weight.cv.F=8.6667",
		"weight.unif.F=76.6667", "weight.M=2600", "weight.guide.M=null", "weight.diffPct.M=null", "weight.cv.M=9", "weight.unif.M=75"},
		cellsOf(w.Cells, weightKeyList...))
	diff(t, "SAPT 25 status", map[string]string{"weight.diffPct.F": "abatere"}, w.Status)
	diff(t, "SAPT 25 reasons", map[string]string{"weight.guide.M": "no_guide", "weight.diffPct.M": "no_guide"}, w.Reasons)

	// The day 05.11: H1.1 and H2 ♀, no ♂ weighing.
	d := dayRow(t, w, day(time.November, 5))
	diff(t, "05.11", []string{"weight.F=1966.2162", "weight.guide.F=1900", "weight.diffPct.F=3.4851", "weight.cv.F=10",
		"weight.unif.F=70", "weight.M=null", "weight.guide.M=null", "weight.diffPct.M=null", "weight.cv.M=null", "weight.unif.M=null"},
		cellsOf(d.Cells, weightKeyList...))
	diff(t, "05.11 status", map[string]string{"weight.diffPct.F": "in_norma"}, d.Status)
	diff(t, "05.11 reasons", map[string]string{"weight.M": "no_weighing", "weight.guide.M": "no_weighing",
		"weight.diffPct.M": "no_weighing", "weight.cv.M": "no_weighing", "weight.unif.M": "no_weighing"}, d.Reasons)

	// SAPT 26 has no weighing: every leaf null with no_weighing.
	w = weekOf(t, resp, 26)
	for _, key := range weightKeyList {
		if v, ok := w.Cells[key]; !ok || v != nil || w.Reasons[key] != ReasonNoWeighing {
			t.Errorf("SAPT 26 %s = %v (present %v), reason %q", key, v, ok, w.Reasons[key])
		}
	}
	if w.Status != nil {
		t.Errorf("SAPT 26 status = %v", w.Status)
	}

	// The totals are "–" (§5.14): null without a reason.
	for _, key := range weightKeyList {
		if v, ok := resp.Totals.Cells[key]; !ok || v != nil {
			t.Errorf("totals %s = %v (present %v)", key, v, ok)
		}
	}
	if resp.Totals.Reasons != nil || resp.Totals.Status != nil {
		t.Errorf("totals reasons %v, status %v", resp.Totals.Reasons, resp.Totals.Status)
	}

	// Detail halls: H1 = H1.1 and H1.2, H2 its own.
	resp = f.build(TableQuery{Tab: "greutate", Detail: "halls"})
	diff(t, "SAPT 25 halls", []string{"weight.F@H1=2050.5051", "weight.diffPct.F@H1=7.9213", "weight.M@H1=2600",
		"weight.F@H2=1900", "weight.diffPct.F@H2=0", "weight.M@H2=null"},
		cellsOf(weekOf(t, resp, 25).Cells, "weight.F@H1", "weight.diffPct.F@H1", "weight.M@H1", "weight.F@H2", "weight.diffPct.F@H2", "weight.M@H2"))

	// Without the cantarire chip in types the tab has no group.
	resp = f.build(TableQuery{Tab: "greutate", Types: []string{"oua"}})
	if len(resp.Groups) != 0 {
		t.Errorf("types=oua groups = %v", groupLeaves(resp.Groups))
	}
}

// TestGreutateGroupsWithoutGuide: without a guide (or on the series view)
// the ghid and față de ghid leaves are left out; without a weighing in the
// period the tab has no group.
func TestGreutateGroupsWithoutGuide(t *testing.T) {
	tb := greutateTab{}
	c := tabCtx{chips: []string{ChipWeighing}, noGuide: true}
	diff(t, "no guide", []string{"cantarire (cantarire): weight.F weight.cv.F weight.unif.F weight.M weight.cv.M weight.unif.M"},
		groupLeaves(tb.groups(c)))
	c.chips = []string{ChipEggs}
	if g := tb.groups(c); len(g) != 0 {
		t.Errorf("no weighing in the period: %v", groupLeaves(g))
	}
}

// TestGreutateDayRows: a week lists only its weighing days (either sex);
// a week without one gets one muted day row with reasons {"*": "no_weighing"}.
func TestGreutateDayRows(t *testing.T) {
	var tb dayPicker = greutateTab{}
	var none, female, male ScopeDay
	female.Weighings.F, male.Weighings.M = 1, 2
	if tb.showDay(none) || !tb.showDay(female) || !tb.showDay(male) {
		t.Errorf("showDay: none %v, ♀ %v, ♂ %v", tb.showDay(none), tb.showDay(female), tb.showDay(male))
	}
	diff(t, "no weighing", map[string]string{"*": "no_weighing"}, tb.noDayReasons())
}
