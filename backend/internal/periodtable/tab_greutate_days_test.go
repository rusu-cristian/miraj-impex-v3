package periodtable

import "testing"

// TestGreutateDays (T6 criterion 1): days[] holds the weighing days only; a
// week without a weighing has one day row dated its last day, cells {} and
// reasons {"*": "no_weighing"}. Other tabs keep every day.
func TestGreutateDays(t *testing.T) {
	f := weighFarmT(t)
	resp := f.build(TableQuery{Tab: "greutate"})
	var heads []string
	for _, w := range resp.Weeks {
		for _, d := range w.Days {
			head := d.Date.String() + " " + d.Weekday
			if len(d.Cells) == 0 {
				head += " " + d.Reasons["*"]
			}
			heads = append(heads, head)
		}
	}
	diff(t, "days", []string{"2026-11-18 Mi no_weighing", "2026-11-16 Lu no_weighing", "2026-11-05 Jo", "2026-11-06 Vi",
		"2026-11-02 Lu no_weighing"}, heads)
	d := weekOf(t, resp, 26).Days[0]
	if d.Cells == nil || d.Sapt != 26 || d.AgeDays != 181 || d.Status != nil {
		t.Errorf("SAPT 26 day row = %+v", d)
	}
	if n := len(weekOf(t, f.build(TableQuery{Tab: "productie"}), 26).Days); n != 7 {
		t.Errorf("Producție SAPT 26 has %d days, want 7", n)
	}
	if n := len(f.build(TableQuery{Tab: "greutate", Grain: "week"}).Weeks[0].Days); n != 0 {
		t.Errorf("grain=week has %d days", n)
	}
}

// TestSeededGreutateDays: Hîrbovăț SAPT 56–59 has one weighing day, 10.11.
func TestSeededGreutateDays(t *testing.T) {
	s := newSeededViews(t)
	resp := s.tabTable(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Tab: "greutate"})
	var heads []string
	for _, w := range resp.Weeks {
		for _, d := range w.Days {
			heads = append(heads, d.Date.String()+" "+d.Reasons["*"])
		}
	}
	diff(t, "days", []string{"2026-11-18 no_weighing", "2026-11-10 ", "2026-11-09 no_weighing", "2026-11-02 no_weighing"}, heads)
}
