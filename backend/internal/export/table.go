package export

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
)

// TableNotes carries the Romanian words of a table sheet, so the Romanian
// copy stays in platform/messages and the writer in this package has none.
type TableNotes struct {
	// Cols are the first three headers: Data, Vârstă (zile), SAPT.
	Cols [3]string
	// Status is the word of a status ("abatere", "în normă").
	Status func(status string) string
	// Reason is the text of a null cell's reason; key is the reasons key
	// ("egg.layPct", or "*@H7" for a whole row). "" leaves it out.
	Reason func(key, reason string) string
	// EmptyCells is the note line: "Celule goale: …".
	EmptyCells func(items []string) string
}

const fixedCols = 3 // Data · Vârstă (zile) · SAPT

// column is a flattened leaf with its format.
type column struct {
	leaf   periodtable.Leaf
	format string
}

// TableSheet writes t as the sheet name (M9-D9): the head lines, two header
// rows (merged groups, then leaves), the week rows with their day, section
// and hall rows, the totals, the "Celule goale" line and t.Notes. A null cell
// is empty; its reason goes to the note line.
func (w *Workbook) TableSheet(name string, head []string, t periodtable.TableResponse, notes TableNotes) error {
	var cols []column
	for _, g := range t.Groups {
		for _, l := range g.Leaves {
			f, ok := formatOf(l)
			if !ok {
				return fmt.Errorf("export: no format for leaf %q", l.ID)
			}
			cols = append(cols, column{l, f})
		}
	}
	s, err := w.newSheet(name, fixedCols+len(cols))
	if err != nil {
		return err
	}
	for i, line := range head {
		var c any = line
		if i == 0 {
			c = s.styled(styleBold, line)
		}
		if err := s.row(c); err != nil {
			return err
		}
	}
	if len(head) > 0 {
		s.blank()
	}

	// Header rows: group labels merged over their leaves, then the leaves.
	groupRow := s.next
	cells := make([]any, 0, fixedCols+len(cols))
	for range fixedCols {
		cells = append(cells, s.styled(styleBoldHeader, nil))
	}
	type span struct{ from, to int }
	var spans []span
	for _, g := range t.Groups {
		for i := range g.Leaves {
			label := ""
			if i == 0 {
				label = g.Label
			}
			cells = append(cells, s.styled(styleBoldHeader, label))
		}
		if n := len(g.Leaves); n > 1 {
			from := len(cells) - n + 1
			spans = append(spans, span{from, len(cells)})
		}
	}
	if err := s.row(cells...); err != nil {
		return err
	}
	for _, sp := range spans {
		if err := s.merge(groupRow, sp.from, sp.to); err != nil {
			return err
		}
	}
	groupOf := map[string]string{}
	for _, g := range t.Groups {
		for _, l := range g.Leaves {
			groupOf[l.ID] = g.Label
		}
	}
	cells = cells[:0]
	for _, c := range notes.Cols {
		cells = append(cells, s.styled(styleBoldHeader, c))
	}
	for _, c := range cols {
		label := c.leaf.Label
		if label == "" {
			label = groupOf[c.leaf.ID] // a one-leaf group (Găini, Masa ouălor) names its column
		}
		cells = append(cells, s.styled(styleBoldHeader, label))
	}
	if err := s.row(cells...); err != nil {
		return err
	}

	tw := &tableWriter{s: s, cols: cols, notes: notes}
	for _, wk := range t.Weeks {
		if err := tw.week(wk, true); err != nil {
			return err
		}
	}
	if t.Totals != nil {
		if err := tw.line(s.styled(styleBold, t.Totals.Label), nil, nil, t.Totals.Cells, t.Totals.Status, t.Totals.Reasons); err != nil {
			return err
		}
	}
	if len(tw.empty) > 0 && notes.EmptyCells != nil {
		s.blank()
		if err := s.row(notes.EmptyCells(tw.empty)); err != nil {
			return err
		}
	}
	for _, n := range t.Notes {
		if err := s.row(n); err != nil {
			return err
		}
	}
	return s.flush()
}

// tableWriter writes the body rows and collects the empty-cell reasons.
type tableWriter struct {
	s     *sheet
	cols  []column
	notes TableNotes
	empty []string // distinct reason texts, first seen first
}

// week writes a week row, then its day, section and hall rows.
func (tw *tableWriter) week(wk periodtable.WeekRow, top bool) error {
	label := tw.s.styled(styleBold, wk.Label)
	if !top {
		label = tw.s.styled("", wk.Label)
	}
	var sapt any
	if top {
		sapt = wk.Sapt
	}
	if err := tw.line(label, nil, sapt, wk.Cells, wk.Status, wk.Reasons); err != nil {
		return err
	}
	for _, d := range wk.Days {
		date := tw.s.styled(FormatDate, d.Date)
		if err := tw.line(date, d.AgeDays, d.Sapt, d.Cells, d.Status, d.Reasons); err != nil {
			return err
		}
	}
	for _, sub := range wk.Sections {
		if err := tw.week(sub, false); err != nil {
			return err
		}
	}
	for _, sub := range wk.Halls {
		if err := tw.week(sub, false); err != nil {
			return err
		}
	}
	return nil
}

// line writes one row: the three fixed columns, then a cell per leaf.
func (tw *tableWriter) line(a, b, c any, cells periodtable.Cells, status, reasons map[string]string) error {
	row := make([]any, 0, fixedCols+len(tw.cols))
	row = append(row, a, b, c)
	for _, col := range tw.cols {
		row = append(row, tw.cell(col, cells, status))
	}
	tw.collect(reasons)
	return tw.s.row(row...)
}

func (tw *tableWriter) cell(col column, cells periodtable.Cells, status map[string]string) any {
	if col.leaf.Kind == periodtable.KindStatus {
		if word := tw.statusWord(col.leaf.ID, status); word != "" {
			return word
		}
		return nil
	}
	n, ok := cells[col.leaf.ID]
	if !ok || n == nil {
		return nil
	}
	return tw.s.styled(col.format, cellValue(*n))
}

// statusWord is the word of a "stare" leaf: abatere when any status of its
// scope (the "@scope" suffix) is abatere, "în normă" when there are some.
func (tw *tableWriter) statusWord(leafID string, status map[string]string) string {
	if tw.notes.Status == nil {
		return ""
	}
	_, scope, _ := strings.Cut(leafID, "@")
	got := ""
	for k, v := range status {
		if _, sc, _ := strings.Cut(k, "@"); sc != scope {
			continue
		}
		if v == string(calc.Abatere) {
			return tw.notes.Status(v)
		}
		got = v
	}
	if got == "" {
		return ""
	}
	return tw.notes.Status(got)
}

// collect adds the reasons of a row to the note line items, once each.
func (tw *tableWriter) collect(reasons map[string]string) {
	if tw.notes.Reason == nil {
		return
	}
	keys := make([]string, 0, len(reasons))
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		text := tw.notes.Reason(k, reasons[k])
		if text == "" {
			continue
		}
		dup := false
		for _, e := range tw.empty {
			dup = dup || e == text
		}
		if !dup {
			tw.empty = append(tw.empty, text)
		}
	}
}
