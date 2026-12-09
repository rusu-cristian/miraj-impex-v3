// Package export writes the .xlsx files of SPEC §7.14 and §10.1 with
// excelize's StreamWriter. It holds the generic writer only: Workbook,
// TableSheet (a periodtable.TableResponse) and RowsSheet (plain sheets). The
// builders decide what goes in; a viewer's lei columns never reach this
// package because they are never built.
package export

import (
	"fmt"
	"io"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

const (
	styleBold       = "bold"
	styleBoldHeader = "boldHeader"
	defaultSheet    = "Sheet1"
)

// Workbook is an .xlsx file under construction. Its styles are created once.
type Workbook struct {
	f      *excelize.File
	styles map[string]int // format name or style name → style id
	used   bool           // the default sheet has been given to a first sheet
}

// NewWorkbook creates the file and its styles.
func NewWorkbook() (*Workbook, error) {
	w := &Workbook{f: excelize.NewFile(), styles: map[string]int{}}
	for name, code := range formatCodes {
		id, err := w.f.NewStyle(&excelize.Style{CustomNumFmt: &code})
		if err != nil {
			_ = w.f.Close()
			return nil, fmt.Errorf("export: style %s: %w", name, err)
		}
		w.styles[name] = id
	}
	for name, st := range map[string]*excelize.Style{
		styleBold:       {Font: &excelize.Font{Bold: true}},
		styleBoldHeader: {Font: &excelize.Font{Bold: true}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}},
	} {
		id, err := w.f.NewStyle(st)
		if err != nil {
			_ = w.f.Close()
			return nil, fmt.Errorf("export: style %s: %w", name, err)
		}
		w.styles[name] = id
	}
	return w, nil
}

// Close releases the file.
func (w *Workbook) Close() error { return w.f.Close() }

// WriteTo writes the .xlsx to out.
func (w *Workbook) WriteTo(out io.Writer) (int64, error) {
	cw := &countWriter{w: out}
	err := w.f.Write(cw)
	return cw.n, err
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// sheet is one StreamWriter with a row counter.
type sheet struct {
	w    *Workbook
	sw   *excelize.StreamWriter
	next int // the next row, 1-based
}

// newSheet adds a sheet (the first one renames the default "Sheet1") and sets
// its column widths: the first column wide, the others narrow.
func (w *Workbook) newSheet(name string, cols int) (*sheet, error) {
	if !w.used {
		if err := w.f.SetSheetName(defaultSheet, name); err != nil {
			return nil, fmt.Errorf("export: sheet %q: %w", name, err)
		}
		w.used = true
	} else if _, err := w.f.NewSheet(name); err != nil {
		return nil, fmt.Errorf("export: sheet %q: %w", name, err)
	}
	sw, err := w.f.NewStreamWriter(name)
	if err != nil {
		return nil, fmt.Errorf("export: sheet %q: %w", name, err)
	}
	if err := sw.SetColWidth(1, 1, 26); err != nil {
		return nil, err
	}
	if cols > 1 {
		if err := sw.SetColWidth(2, cols, 13); err != nil {
			return nil, err
		}
	}
	return &sheet{w: w, sw: sw, next: 1}, nil
}

// row writes cells at the next row. A cell is a value (nil = empty) or a
// styled excelize.Cell.
func (s *sheet) row(cells ...any) error {
	name, err := excelize.CoordinatesToCellName(1, s.next)
	if err != nil {
		return err
	}
	s.next++
	return s.sw.SetRow(name, cells)
}

func (s *sheet) blank() { s.next++ }

// merge merges the columns from..to (1-based) of row.
func (s *sheet) merge(row, from, to int) error {
	a, err := excelize.CoordinatesToCellName(from, row)
	if err != nil {
		return err
	}
	b, err := excelize.CoordinatesToCellName(to, row)
	if err != nil {
		return err
	}
	return s.sw.MergeCell(a, b)
}

func (s *sheet) flush() error { return s.sw.Flush() }

// styled is a value with the named style or format.
func (s *sheet) styled(style string, v any) excelize.Cell {
	return excelize.Cell{StyleID: s.w.styles[style], Value: cellValue(v)}
}

// cellValue converts a table or row value for a cell: num.Num → a number (4
// decimals as on the wire), timex.Day → a date at UTC midnight, others as is.
func cellValue(v any) any {
	switch x := v.(type) {
	case num.Num:
		return num.Round(x.Decimal(), num.JSONPlaces).InexactFloat64()
	case *num.Num:
		if x == nil {
			return nil
		}
		return num.Round(x.Decimal(), num.JSONPlaces).InexactFloat64()
	case timex.Day:
		return x.UTCMidnight()
	case time.Time:
		return x
	}
	return v
}
