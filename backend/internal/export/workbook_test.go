package export

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

func n(i int64) *num.Num { v := num.FromInt(i); return &v }

func testNotes() TableNotes {
	return TableNotes{
		Cols:   [3]string{"Data", "Vârstă (zile)", "SAPT"},
		Status: func(s string) string { return map[string]string{"abatere": "abatere", "in_norma": "în normă"}[s] },
		Reason: func(key, reason string) string { return "reason " + reason },
		EmptyCells: func(items []string) string {
			return "Celule goale: " + strings.Join(items, "; ")
		},
	}
}

// syntheticTable is two weeks: SAPT 47 with 2 day rows and 2 hall rows, SAPT
// 46 with a null cell (no_guide), totals and a status leaf.
func syntheticTable() periodtable.TableResponse {
	d := timex.MustDay
	return periodtable.TableResponse{
		Groups: []periodtable.Group{
			{ID: "gaini", Label: "Găini", Leaves: []periodtable.Leaf{{ID: "hens", Kind: periodtable.KindLevel}}},
			{ID: "ouat", Label: "Ouat", Leaves: []periodtable.Leaf{
				{ID: "egg.total", Label: "Ouă", Kind: periodtable.KindCount},
				{ID: "egg.layPct", Label: "% ouat", Kind: periodtable.KindRate},
				{ID: "egg.state", Label: "Stare", Kind: periodtable.KindStatus},
			}},
		},
		Weeks: []periodtable.WeekRow{
			{
				Sapt: 47, Label: "SAPT 47", Cells: periodtable.Cells{"hens": n(3872), "egg.total": n(11806)},
				Days: []periodtable.DayRow{
					{Date: d(2026, time.November, 17), AgeDays: 330, Sapt: 47, Cells: periodtable.Cells{"egg.total": n(1700)}},
					{Date: d(2026, time.November, 18), AgeDays: 331, Sapt: 47, Cells: periodtable.Cells{"egg.total": n(1706)}},
				},
				Halls: []periodtable.WeekRow{
					{Label: "H5", Cells: periodtable.Cells{"egg.total": n(7000)}},
					{Label: "H6", Cells: periodtable.Cells{"egg.total": n(4806)}},
				},
			},
			{
				Sapt: 46, Label: "SAPT 46", Cells: periodtable.Cells{"egg.total": n(9000), "egg.layPct": nil},
				Reasons: map[string]string{"egg.layPct": "no_guide"},
				Status:  map[string]string{"egg.layPct": "abatere"},
			},
		},
		Totals: &periodtable.Totals{Label: "Total", Cells: periodtable.Cells{"egg.total": n(20806)}, Reasons: map[string]string{"egg.layPct": "no_guide"}},
		Notes:  []string{"Definiție."},
	}
}

func reopen(t *testing.T, w *Workbook) *excelize.File {
	t.Helper()
	var buf bytes.Buffer
	written, err := w.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if written != int64(buf.Len()) || written == 0 {
		t.Fatalf("WriteTo = %d, buffer has %d", written, buf.Len())
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestTableSheetRoundTrip(t *testing.T) {
	w, err := NewWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.TableSheet("Păsări", []string{"Hîrbovăț", "Exportat"}, syntheticTable(), testNotes()); err != nil {
		t.Fatal(err)
	}
	f := reopen(t, w)

	if got := f.GetSheetList(); len(got) != 1 || got[0] != "Păsări" {
		t.Fatalf("sheets = %v, want only Păsări (Sheet1 renamed)", got)
	}
	str := func(cell string) string {
		v, err := f.GetCellValue("Păsări", cell)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	raw := func(cell string) string {
		v, err := f.GetCellValue("Păsări", cell, excelize.Options{RawCellValue: true})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	style := func(cell string) *excelize.Style {
		id, err := f.GetCellStyle("Păsări", cell)
		if err != nil {
			t.Fatal(err)
		}
		st, err := f.GetStyle(id)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	merges, err := f.GetMergeCells("Păsări")
	if err != nil {
		t.Fatal(err)
	}
	if len(merges) != 1 || merges[0].GetStartAxis() != "E4" || merges[0].GetEndAxis() != "G4" || merges[0].GetCellValue() != "Ouat" {
		t.Errorf("merges = %v, want one E4:G4 \"Ouat\"", merges)
	}
	if str("D4") != "Găini" {
		t.Errorf("D4 = %q, want the single-leaf group label", str("D4"))
	}
	for cell, want := range map[string]string{"A5": "Data", "B5": "Vârstă (zile)", "C5": "SAPT", "D5": "Găini", "E5": "Ouă", "F5": "% ouat", "G5": "Stare"} {
		if got := str(cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}

	if str("A6") != "SAPT 47" || style("A6").Font == nil || !style("A6").Font.Bold {
		t.Errorf("week label A6 = %q bold=%v", str("A6"), style("A6").Font != nil && style("A6").Font.Bold)
	}
	if got := raw("A7"); got != "46343" || str("A7") != "17.11.2026" {
		t.Errorf("A7 raw %q shown %q, want serial 46343 shown 17.11.2026", got, str("A7"))
	}
	if cf := style("A7").CustomNumFmt; cf == nil || *cf != "dd.mm.yyyy" {
		t.Errorf("A7 format = %v, want dd.mm.yyyy", cf)
	}
	if raw("B7") != "330" || raw("C7") != "47" {
		t.Errorf("B7, C7 = %q, %q", raw("B7"), raw("C7"))
	}
	if raw("E6") != "11806" {
		t.Errorf("E6 raw = %q, want the number 11806", raw("E6"))
	}
	if cf := style("E6").CustomNumFmt; cf == nil || *cf != "#,##0" {
		t.Errorf("E6 format = %v", cf)
	}
	if str("A9") != "H5" || raw("E10") != "4806" {
		t.Errorf("hall rows: A9 = %q, E10 = %q", str("A9"), raw("E10"))
	}
	if raw("F11") != "" || raw("E11") != "9000" {
		t.Errorf("null cell F11 = %q, want empty", raw("F11"))
	}
	if str("G11") != "abatere" {
		t.Errorf("status leaf G11 = %q", str("G11"))
	}
	if str("A12") != "Total" || raw("E12") != "20806" {
		t.Errorf("totals A12 = %q E12 = %q", str("A12"), raw("E12"))
	}
	// The reason of the two null cells is listed once.
	if got := str("A14"); got != "Celule goale: reason no_guide" {
		t.Errorf("A14 = %q", got)
	}
	if str("A15") != "Definiție." {
		t.Errorf("A15 = %q, want the table note", str("A15"))
	}
}

func TestTableSheetUnknownLeaf(t *testing.T) {
	w, err := NewWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	tr := periodtable.TableResponse{Groups: []periodtable.Group{{ID: "x", Leaves: []periodtable.Leaf{{ID: "mystery.F"}}}}}
	if err := w.TableSheet("X", nil, tr, testNotes()); err == nil {
		t.Fatal("a leaf without a format wrote a sheet")
	}
}

func TestRowsSheetAndSecondSheet(t *testing.T) {
	w, err := NewWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.RowsSheet("Stoc", []string{"Cap"}, []string{"Dată", "Kg", "Lei"},
		[][]any{{timex.MustDay(2026, time.November, 18), num.MustParse("2457.9"), nil}}, []string{FormatDate, FormatKg, FormatLei}); err != nil {
		t.Fatal(err)
	}
	if err := w.RowsSheet("Livrări", nil, []string{"A"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.RowsSheet("Rău", nil, []string{"A"}, [][]any{{1}}, []string{"nope"}); err == nil {
		t.Fatal("unknown format accepted")
	}
	f := reopen(t, w)
	if got := f.GetSheetList(); len(got) != 3 || got[0] != "Stoc" || got[1] != "Livrări" {
		t.Fatalf("sheets = %v", got)
	}
	if v, _ := f.GetCellValue("Stoc", "B4", excelize.Options{RawCellValue: true}); v != "2457.9" {
		t.Errorf("B4 = %q", v)
	}
	if v, _ := f.GetCellValue("Stoc", "C4"); v != "" {
		t.Errorf("nil C4 = %q, want empty", v)
	}
}

// Farm names that are equal after the 31-character cut get different sheet
// names, each within the limit (COR-1).
func TestUniqueSheetName(t *testing.T) {
	used := map[string]bool{}
	a := uniqueSheetName("Consum Ferma cu un nume foarte lung Nord", used)
	b := uniqueSheetName("Consum Ferma cu un nume foarte lung Sud", used)
	c := uniqueSheetName("consum ferma cu un nume foarte lung est", used)
	if a == b || b == c || a == c {
		t.Fatalf("names collide: %q %q %q", a, b, c)
	}
	for _, n := range []string{a, b, c} {
		if l := len([]rune(n)); l > maxSheetName {
			t.Errorf("%q is %d characters", n, l)
		}
	}
	if !strings.HasSuffix(b, " 2") || !strings.HasSuffix(c, " 3") {
		t.Errorf("suffixes: %q %q", b, c)
	}
}
