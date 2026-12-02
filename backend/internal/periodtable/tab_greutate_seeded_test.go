package periodtable

import (
	"testing"
)

// TestSeededGreutate (T6 criterion 2): the S4 Greutate board (Hîrbovăț,
// SAPT 56–59), the Telița farm SAPT 21 (bird-weighted over H1, H2, H3, H6)
// and the Telița H1 section (golden 32).
func TestSeededGreutate(t *testing.T) {
	s := newSeededViews(t)
	resp := s.tabTable(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "greutate"})

	w58 := weekOf(t, resp, 58)
	diff(t, "Hîrbovăț SAPT 58", []string{"weight.F=3960", "weight.guide.F=null", "weight.diffPct.F=null", "weight.cv.F=8.1",
		"weight.unif.F=79", "weight.M=4870", "weight.guide.M=null", "weight.diffPct.M=null", "weight.cv.M=9.4", "weight.unif.M=74"},
		cells1(w58.Cells, weightKeyList...))
	diff(t, "Hîrbovăț SAPT 58 reasons", map[string]string{"weight.guide.F": "no_guide", "weight.diffPct.F": "no_guide",
		"weight.guide.M": "no_guide", "weight.diffPct.M": "no_guide"}, w58.Reasons)
	if w58.Status != nil {
		t.Errorf("SAPT 58 status = %v", w58.Status)
	}
	diff(t, "10.11", cellsOf(w58.Cells, weightKeyList...), cellsOf(dayRow(t, w58, day(11, 10)).Cells, weightKeyList...))
	for _, k := range []int{56, 57, 59} {
		w := weekOf(t, resp, k)
		for _, key := range weightKeyList {
			if cell(w.Cells, key) != "null" || w.Reasons[key] != ReasonNoWeighing {
				t.Errorf("SAPT %d %s = %s, reason %q", k, key, cell(w.Cells, key), w.Reasons[key])
			}
		}
	}
	for _, key := range weightKeyList {
		if cell(resp.Totals.Cells, key) != "null" {
			t.Errorf("foot %s = %s", key, cell(resp.Totals.Cells, key))
		}
	}
	if resp.Totals.Reasons != nil {
		t.Errorf("foot reasons = %v", resp.Totals.Reasons)
	}

	telita := s.id("farm:telita")
	resp = s.tabTable(TableQuery{View: "farm", FarmID: telita, Tab: "greutate"})
	w21 := weekOf(t, resp, 21)
	diff(t, "Telița SAPT 21", []string{"weight.F=2530.7", "weight.guide.F=2370", "weight.diffPct.F=6.8", "weight.cv.F=7.8",
		"weight.unif.F=80"}, cells1(w21.Cells, KeyWeightF, KeyWeightGuideF, KeyWeightDiffF, KeyWeightCVF, KeyWeightUnifF))
	if w21.Status["weight.diffPct.F"] != "abatere" {
		t.Errorf("Telița SAPT 21 status = %v", w21.Status)
	}

	h1 := s.lookup(`select s.id from section s join farm f on f.id = s.farm_id where f.name_key = 'telita' and s.code = 'H1'`)
	resp = s.tabTable(TableQuery{View: "section", SectionID: &h1, Tab: "greutate"})
	w21 = weekOf(t, resp, 21)
	diff(t, "Telița H1 SAPT 21 (golden 32)", []string{"weight.F=2553", "weight.guide.F=2370", "weight.diffPct.F=7.7"},
		cells1(w21.Cells, KeyWeightF, KeyWeightGuideF, KeyWeightDiffF))
	if w21.Status["weight.diffPct.F"] != "abatere" {
		t.Errorf("Telița H1 SAPT 21 status = %v", w21.Status)
	}
}
