package export

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
)

const maxSheetName = 31

// Feed is the export of Rapoarte › Hrană (§7.14, M9-D9, Q17): "Stoc",
// "Livrări" (every delivery of the period, with lei only for a manager or the
// owner), "Consum" (the report-feed table of each farm, every week) and, for a
// manager or the owner, "Cost". The errors are those of GET /api/reports/feed:
// 403 FARM_FORBIDDEN, 404 NOT_FOUND for an unknown farm, 400 VALIDATION on a
// period that ends after today.
func (s *Service) Feed(ctx context.Context, p auth.Principal, q reportQuery) (*File, error) {
	if q.farmID != nil && !p.CanSeeFarm(*q.farmID) {
		return nil, httpx.FarmForbidden()
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	if q.period.Kind == calc.PeriodInterval && q.period.To.After(today) {
		return nil, httpx.Validation(httpx.Issue{
			Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.IntervalInFuture(q.period.To, today),
		})
	}
	in := reports.Input{Principal: p, FarmID: q.farmID, Period: q.period, Today: today, Now: now}
	var data reports.FeedExportData
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		data, err = reports.FeedExport(ctx, tx, in)
		return err
	})
	if errors.Is(err, reports.ErrFarmNotFound) {
		return nil, httpx.NotFound()
	}
	if err != nil {
		return nil, err
	}
	return feedFile(data, q.farmID, p.Name, now)
}

// feedFile writes the workbook of a built feed export.
func feedFile(d reports.FeedExportData, farmID *uuid.UUID, by string, at time.Time) (*File, error) {
	title := messages.ScopeAllFarms()
	if farmID != nil {
		title = ""
	}
	if farmID != nil {
		title = feedFarm(d)
	}
	var first, last timex.Day
	saptFrom, saptTo, label := 0, 0, ""
	for i, c := range d.Consum {
		pi := c.Table.Period
		if i == 0 || pi.From.Before(first) {
			first = pi.From
		}
		if i == 0 || pi.To.After(last) {
			last = pi.To
		}
		if i == 0 {
			saptFrom, saptTo, label = pi.SaptFrom, pi.SaptTo, pi.Label
		}
	}
	head := []string{title}
	if label != "" {
		head = append(head, label)
	}
	head = append(head, messages.ExportedBy(by, at))

	wb, err := NewWorkbook()
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*File, error) { _ = wb.Close(); return nil, err }
	if err := wb.RowsSheet(messages.ExportSheetStock(), head, stockHeader(), stockRows(d.Stock), stockFormats()); err != nil {
		return fail(err)
	}
	if err := wb.RowsSheet(messages.ExportSheetDeliveries(), head, messages.ExportHeadersDeliveries(d.Prices), deliveryRows(d.Deliveries, d.Prices), deliveryFormats(d.Prices)); err != nil {
		return fail(err)
	}
	usedNames := map[string]bool{}
	for _, c := range d.Consum {
		name := messages.ExportSheetConsumption()
		if len(d.Consum) > 1 {
			name = uniqueSheetName(name+" "+c.Farm, usedNames)
		}
		h := append(append([]string(nil), head[:len(head)-1]...), c.Farm, head[len(head)-1])
		if farmID != nil {
			h = head
		}
		if err := wb.TableSheet(name, h, c.Table, tableNotes()); err != nil {
			return fail(err)
		}
	}
	if d.Cost != nil {
		if err := wb.RowsSheet(messages.ExportSheetCost(), head, messages.ExportHeadersCost(), costRows(*d.Cost), costFormats()); err != nil {
			return fail(err)
		}
	}
	word := messages.ExportFileFeed()
	name := fileWord(title) + "-" + fileWord(word) + ".xlsx"
	switch {
	case farmID != nil && len(d.Consum) > 0:
		name = FileName(title, word, saptFrom, saptTo)
	case len(d.Consum) > 0:
		name = fileWord(messages.ExportFileAllFarms()) + "-" + fileWord(word) + "-" + fmtx.Day(first) + "-" + fmtx.Day(last) + ".xlsx"
	case farmID == nil:
		name = fileWord(messages.ExportFileAllFarms()) + "-" + fileWord(word) + ".xlsx"
	}
	return &File{Name: name, wb: wb}, nil
}

// feedFarm is the name of the one farm of a single-farm export: its Consum
// table's, else its Stoc row's.
func feedFarm(d reports.FeedExportData) string {
	if len(d.Consum) > 0 {
		return d.Consum[0].Farm
	}
	for _, r := range d.Stock {
		switch r := r.(type) {
		case reports.TypeStock:
			return r.Farm
		case reports.FarmStock:
			return r.Farm
		}
	}
	return messages.ExportFileAllFarms()
}

// sheetName cuts a sheet name to the 31 characters Excel allows.
func sheetName(s string) string {
	r := []rune(strings.NewReplacer("[", "", "]", "", ":", "", "*", "", "?", "", "/", "", `\`, "").Replace(s))
	if len(r) > maxSheetName {
		r = r[:maxSheetName]
	}
	return string(r)
}

// uniqueSheetName is sheetName(s), made different from every name in used
// (compared without case, as Excel does) by a numeric suffix " 2", " 3", …
// that keeps the total within 31 characters; it records the name it returns.
func uniqueSheetName(s string, used map[string]bool) string {
	name := sheetName(s)
	for n := 2; used[strings.ToLower(name)]; n++ {
		suffix := " " + strconv.Itoa(n)
		r := []rune(sheetName(s))
		if len(r)+len(suffix) > maxSheetName {
			r = r[:maxSheetName-len(suffix)]
		}
		name = string(r) + suffix
	}
	used[strings.ToLower(name)] = true
	return name
}

// sexWord is ♀ or ♂ for a feed type's sex; nil (both sexes) is an empty cell.
func sexWord(forSex *string) any {
	switch {
	case forSex == nil:
		return nil
	case *forSex == "F":
		return messages.LeafHens()
	case *forSex == "M":
		return messages.LeafRoosters()
	}
	return *forSex
}

func lampWord(l calc.Status) any {
	switch l {
	case calc.Abatere:
		return messages.ExportStatusOff()
	case calc.InNorma:
		return messages.ExportStatusOk()
	}
	return nil // oprit: the reason says it
}

// stockRows: farm · type · sex · kg · days left · avg g... · run-out · lamp ·
// reason · sub line. A farm without an open cycle has only farm, lamp, reason
// and sub.
func stockRows(rows []reports.StockRow) [][]any {
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		switch r := r.(type) {
		case reports.TypeStock:
			out = append(out, []any{
				r.Farm, r.Type, sexWord(r.ForSex), r.Kg, nilNum(r.DaysLeft), r.AvgDaily, nilDay(r.RunOut), lampWord(r.Lamp), nilStr(r.Reason),
			})
		case reports.FarmStock:
			out = append(out, []any{r.Farm, nil, nil, nil, nil, nil, nil, lampWord(r.Lamp), nilStr(r.Reason), nilStr(r.Sub)})
		}
	}
	return out
}

// stockHeader is the Stoc header row: the columns, Motiv and Ultimul ciclu.
func stockHeader() []string {
	return append(messages.ExportHeadersStock(), messages.ExportHeadReason(), messages.ExportHeadLastCycle())
}

func stockFormats() []string {
	return []string{FormatText, FormatText, FormatText, FormatKg, FormatDec1, FormatKg, FormatDate}
}

// deliveryRows: farm · date · type · sex · kg, then price per kg and total
// lei when the caller sees prices (an unpriced delivery leaves them empty).
func deliveryRows(rows []reports.ExportDelivery, prices bool) [][]any {
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		row := []any{r.Farm, r.Date, r.Type, sexWord(r.ForSex), r.Kg}
		if prices {
			var perKg, total *num.Num
			if r.Lei != nil {
				perKg, total = r.Lei.PricePerKg, r.Lei.TotalLei
			}
			row = append(row, nilNum(perKg), nilNum(total))
		}
		out = append(out, row)
	}
	return out
}

func deliveryFormats(prices bool) []string {
	f := []string{FormatText, FormatDate, FormatText, FormatText, FormatKg}
	if prices {
		f = append(f, FormatLei, FormatLei)
	}
	return f
}

// costRows: one row per cycle then the series total: label · span · priced
// count · kg · lei · ♀ birds · ♂ birds · eggs · lei per bird · lei per egg ·
// the reason of a missing lei per egg · unpriced count · kg · span.
func costRows(c reports.Cost) [][]any {
	out := make([][]any, 0, len(c.Cycles)+1)
	for _, r := range c.Cycles {
		row := []any{
			r.Label, r.Span, r.PricedCount, r.Kg, r.Lei, r.Birds.F, r.Birds.M, nilInt(r.Eggs),
			nilNum(r.LeiPerBird), nilNum(r.LeiPerEgg), nilStr(r.EggReason),
		}
		if u := r.Unpriced; u != nil {
			row = append(row, u.Count, u.Kg, u.Span)
		}
		out = append(out, row)
	}
	if t := c.Total; t != nil {
		out = append(out, []any{
			t.Label, nil, nil, t.Kg, t.Lei, t.Birds.F, t.Birds.M, t.Eggs,
			nilNum(t.LeiPerBird), nilNum(t.LeiPerEgg), nilStr(t.EggReason), nil, t.ExcludedKg,
		})
	}
	return out
}

func costFormats() []string {
	return []string{
		FormatText, FormatText, FormatCount, FormatKg, FormatLei, FormatCount, FormatCount, FormatCount,
		FormatLei, FormatLei, FormatText, FormatCount, FormatKg,
	}
}

// nilNum, nilInt, nilStr and nilDay turn an absent value into an empty cell.
func nilNum(n *num.Num) any {
	if n == nil {
		return nil
	}
	return *n
}

func nilInt(i *int) any {
	if i == nil {
		return nil
	}
	return *i
}

func nilStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nilDay(d *timex.Day) any {
	if d == nil {
		return nil
	}
	return *d
}
