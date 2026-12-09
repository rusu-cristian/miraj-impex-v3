package export

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The tab ids of GET /api/table (§7.4), in the order of the tab bar, with the
// sheet name and the file-name word of each.
const (
	tabSummary    = "rezumat"
	tabBirds      = "pasari"
	tabFeed       = "hrana"
	tabWeight     = "greutate"
	tabProduction = "productie"
)

type pageTab struct {
	id    string
	sheet func() string
	file  func() string
}

var pageTabs = []pageTab{
	{tabSummary, messages.ExportSheetSummary, messages.ExportFileSummary},
	{tabBirds, messages.ExportSheetBirds, messages.ExportFileBirds},
	{tabFeed, messages.ExportSheetFeed, messages.ExportFileFeed},
	{tabWeight, messages.ExportSheetWeight, messages.ExportFileWeight},
	{tabProduction, messages.ExportSheetProduction, messages.ExportFileProduction},
}

// sheetData is one tab's table, every week of the period.
type sheetData struct {
	name  string
	table periodtable.TableResponse
}

// page is everything read for a page export.
type page struct {
	label     string // the file name's first word: the farm, the section's farm and code, or the series
	head      []string
	saptFrom  int
	saptTo    int
	sheets    []sheetData
	requested pageTab
}

// readPage builds every tab of the page of q (M9-D9) with all the weeks of
// the period: FromSapt = 1 is clipped to the period's first week by
// calc.Paginate, so a single Build per tab returns every week (Verify 4).
func readPage(ctx context.Context, db dbq.DBTX, in periodtable.Input, q periodtable.TableQuery) (page, error) {
	tabs := pageTabs
	if q.View == "series" {
		tabs = tabs[1:] // the series page has no Rezumat
	}
	want := q.Tab
	if want == "" {
		want = tabs[0].id
	}
	one := 1
	q.Before, q.Count, q.Sapt, q.FromSapt = nil, 0, nil, &one

	var pg page
	var first *periodtable.TableResponse
	for _, t := range tabs {
		if t.id == want {
			pg.requested = t
		}
		tq := q
		tq.Tab = t.id
		if t.id == tabSummary {
			tq.Detail = "" // Rezumat has no detail groups
		}
		in.Query = tq
		res, err := periodtable.Build(ctx, db, in)
		if errors.Is(err, periodtable.ErrTabNotForCycle) && t.id == tabProduction {
			continue // a growth cycle has no Producție
		}
		if err != nil {
			return page{}, err
		}
		if first == nil {
			first = &res
		}
		pg.sheets = append(pg.sheets, sheetData{t.sheet(), res})
	}
	if first == nil {
		return page{}, periodtable.ErrUnsupported
	}
	pg.saptFrom, pg.saptTo = first.Period.SaptFrom, first.Period.SaptTo
	var err error
	if pg.label, pg.head, err = pageHead(ctx, db, *first, in); err != nil {
		return page{}, err
	}
	return pg, nil
}

// pageHead is the file's first name word and the head lines of every sheet
// but the "Exportat de" line: the farm (the section's or the series' name),
// the cycle line and the period.
func pageHead(ctx context.Context, db dbq.DBTX, res periodtable.TableResponse, in periodtable.Input) (string, []string, error) {
	q := dbq.New(db)
	sc := res.Scope
	var title, label, cycle string
	switch {
	case sc.SeriesID != nil && sc.FarmID == nil: // the series view
		s, err := q.SeriesGet(ctx, *sc.SeriesID)
		if err != nil {
			return "", nil, fmt.Errorf("export: series: %w", err)
		}
		farms := messages.ScopeYourFarms()
		if in.Farms.All {
			farms = messages.ScopeAllFarms()
		}
		var to *timex.Day
		if res.Period.To != in.Today {
			to = &res.Period.To
		}
		title, label = s.Name, s.Name
		cycle = messages.ExportCycleLine(s.Name, farms, res.Period.From, to, res.Period.SaptFrom, res.Period.SaptTo)
	case sc.FarmID != nil:
		f, err := q.FarmsGetFarm(ctx, *sc.FarmID)
		if err != nil {
			return "", nil, fmt.Errorf("export: farm: %w", err)
		}
		title, label = f.Name, f.Name
		if sc.SectionID != nil {
			title, label = f.Name+" · "+sc.Label, f.Name+" "+sc.Label
		}
		if sc.CycleID != nil {
			c, err := calc.CycleByID(ctx, db, *sc.FarmID, *sc.CycleID)
			if err != nil {
				return "", nil, fmt.Errorf("export: cycle: %w", err)
			}
			cycle = messages.ExportCycleLine(c.SeriesName, f.Name, c.StartDate, c.EndDate, res.Period.SaptFrom, res.Period.SaptTo)
		}
	}
	head := []string{title}
	if cycle != "" {
		head = append(head, cycle)
	}
	head = append(head, res.Period.Label)
	return label, head, nil
}

// workbook writes the sheets and returns the finished file.
func (pg page) workbook(by string, at time.Time) (*File, error) {
	wb, err := NewWorkbook()
	if err != nil {
		return nil, err
	}
	head := append(append([]string(nil), pg.head...), messages.ExportedBy(by, at))
	for _, s := range pg.sheets {
		if err := wb.TableSheet(s.name, head, s.table, tableNotes()); err != nil {
			_ = wb.Close()
			return nil, err
		}
	}
	return &File{Name: FileName(pg.label, pg.requested.file(), pg.saptFrom, pg.saptTo), wb: wb}, nil
}

// tableNotes is the Romanian wording of a table sheet (M9-D9).
func tableNotes() TableNotes {
	return TableNotes{
		Cols:       [3]string{messages.ExportHeadDate(), messages.ExportHeadAge(), messages.ExportHeadSapt()},
		Status:     statusWord,
		Reason:     reasonText,
		EmptyCells: messages.ExportEmptyCells,
	}
}

func statusWord(status string) string {
	if status == string(calc.Abatere) {
		return messages.ExportStatusOff()
	}
	return messages.ExportStatusOk()
}

// reasonText is the note-line item of a null cell's reason; key is the
// reasons key, whose "@H7" suffix names a hall or section. Reasons that have
// no word (a past cycle's "no_flock_count", "unpriced", "hall_eggs") add no
// item: the table's own notes say it.
func reasonText(key, reason string) string {
	word := ""
	switch {
	case reason == periodtable.ReasonMissing:
		word = messages.ExportReasonMissing()
		if strings.HasPrefix(key, "feed.") {
			word = messages.ExportReasonNoFeed()
		}
	case reason == periodtable.ReasonNoGuide:
		word = messages.ExportReasonNoGuide()
	case reason == periodtable.ReasonNoWeighing:
		word = messages.ExportReasonNoWeighing()
	case reason == periodtable.ReasonEmptying:
		word = messages.ExportReasonEmptying()
	case strings.HasPrefix(reason, periodtable.ReasonEmptySince):
		day, err := timex.ParseDay(strings.TrimPrefix(reason, periodtable.ReasonEmptySince))
		if err != nil {
			return ""
		}
		word = messages.ExportReasonEmptySince(day)
	default:
		return ""
	}
	if _, scope, ok := strings.Cut(key, "@"); ok {
		return scope + " " + word
	}
	return word
}
