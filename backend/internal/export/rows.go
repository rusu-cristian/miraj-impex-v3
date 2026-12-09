package export

import (
	"fmt"
	"slices"
)

// RowsSheet writes a plain sheet (stats, stock, deliveries, cost): the head
// lines, one bold header row (left out when every header is empty), then rows. formats names the format of each
// column (the Format* constants; "" is text). A nil value is an empty cell;
// a num.Num is a number and a timex.Day a date.
func (w *Workbook) RowsSheet(name string, head, header []string, rows [][]any, formats []string) error {
	s, err := w.newSheet(name, len(header))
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
	if slices.ContainsFunc(header, func(h string) bool { return h != "" }) {
		hc := make([]any, len(header))
		for i, h := range header {
			hc[i] = s.styled(styleBoldHeader, h)
		}
		if err := s.row(hc...); err != nil {
			return err
		}
	}
	for ri, r := range rows {
		cells := make([]any, len(r))
		for i, v := range r {
			f := ""
			if i < len(formats) {
				f = formats[i]
			}
			if _, ok := w.styles[f]; f != "" && !ok {
				return fmt.Errorf("export: row %d: unknown format %q", ri, f)
			}
			if cellValue(v) != nil {
				cells[i] = s.styled(f, v)
			}
		}
		if err := s.row(cells...); err != nil {
			return err
		}
	}
	return s.flush()
}
