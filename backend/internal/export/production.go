package export

import (
	"context"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
)

// Production is the export of Rapoarte › Producție (§7.14, M9-D9, Q17): the
// sheets "Producție" (the report table, every week of the period), "Ouat pe
// săptămâni" (the readout series: SAPT, efectiv, ghid) and "Indicatori" (the
// six stats). The errors are those of GET /api/reports/production, plus 404
// NOT_FOUND when the caller has no laying farm (no table to export). Viewers
// get the same file: the report has no price.
func (s *Service) Production(ctx context.Context, p auth.Principal, q reportQuery) (*File, error) {
	now := s.clock.Now()
	var res reports.ProductionResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = reports.BuildProduction(ctx, tx, reports.ProductionInput{
			Principal: p, Query: q.production(), AllWeeks: true, Today: timex.DayOf(now), Now: now,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	if res.Empty != nil || res.Table == nil || res.Filters.FarmID == nil {
		return nil, httpx.NotFound()
	}
	return productionFile(res, p.Name, now)
}

// productionFile writes the workbook of a built report.
func productionFile(res reports.ProductionResponse, by string, at time.Time) (*File, error) {
	farm := ""
	for _, f := range res.Filters.Farms {
		if f.ID == *res.Filters.FarmID {
			farm = f.Name
		}
	}
	table := *res.Table
	head := []string{res.Title, table.Period.Label, messages.ExportedBy(by, at)}
	wb, err := NewWorkbook()
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*File, error) { _ = wb.Close(); return nil, err }
	if err := wb.TableSheet(messages.ExportSheetProduction(), head, table, tableNotes()); err != nil {
		return fail(err)
	}
	if res.Readout != nil {
		if err := wb.RowsSheet(messages.ExportSheetLayWeekly(), head, readoutHeader(*res.Readout), readoutRows(*res.Readout),
			[]string{FormatText, FormatDec1, FormatDec1}); err != nil {
			return fail(err)
		}
	}
	if len(res.Stats) > 0 {
		if err := wb.RowsSheet(messages.ExportSheetStats(), head, messages.ExportHeadersStats(), statRows(res.Stats), statFormats()); err != nil {
			return fail(err)
		}
	}
	return &File{Name: FileName(farm, messages.ExportFileProduction(), table.Period.SaptFrom, table.Period.SaptTo), wb: wb}, nil
}

// readoutHeader is SAPT · efectiv · ghid; a past cycle without a flock count
// has the eggs per week and no guide.
func readoutHeader(r farms.Readout) []string {
	if r.Kind == reports.ReadoutKindEggs {
		return []string{messages.ExportHeadSapt(), messages.LeafEggs()}
	}
	return []string{messages.ExportHeadSapt(), messages.LeafActual(), messages.LeafGuide()}
}

func readoutRows(r farms.Readout) [][]any {
	rows := make([][]any, 0, len(r.Series))
	for _, pt := range r.Series {
		row := []any{pt.Sapt, nilNum(pt.Value)}
		if r.Kind != reports.ReadoutKindEggs {
			row = append(row, nilNum(pt.Guide))
		}
		rows = append(rows, row)
	}
	return rows
}

// statRows are label · value · ♂ value (the cumulative mortality) · unit ·
// the Mono lines, one cell each. The unit is the symbol of the stat's unit key.
func statRows(stats []reports.ProductionStat) [][]any {
	rows := make([][]any, 0, len(stats))
	for _, st := range stats {
		row := []any{st.Label, nilNum(st.Value), nilNum(st.ValueM), statUnit(st.Unit)}
		for _, l := range st.Lines {
			row = append(row, l)
		}
		rows = append(rows, row)
	}
	return rows
}

func statFormats() []string { return []string{FormatText, FormatDec1, FormatDec1} }

// statUnit is the symbol of a stat's unit key (eggs, pct, g).
func statUnit(unit string) string {
	switch unit {
	case "eggs":
		return messages.LeafEggs()
	case "pct":
		return messages.LeafPct()
	}
	return unit // "g"
}
