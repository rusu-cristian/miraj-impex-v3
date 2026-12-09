package periodtable

import (
	"net/url"
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// chartParams are the query parameters of GET /api/charts (§7.4b, Q8): the
// table's scope parameters. The paging ones (before, count, sapt, fromSapt),
// grain and types are unknown here: the charts cover the whole period.
var chartParams = []string{
	paramView, paramFarmID, paramSectionID, paramSeriesID, paramCycleID, paramTab, paramPeriod, paramDetail,
}

// ChartsQuery is the parsed query string of GET /api/charts.
type ChartsQuery struct {
	View      string     // farm | section | series
	FarmID    *uuid.UUID // farmId
	SectionID *uuid.UUID // sectionId
	SeriesID  *uuid.UUID // seriesId
	CycleID   *uuid.UUID // cycleId (nil = open cycle, else the latest)
	Tab       string     // pasari | hrana | greutate | productie ("" = pasari on the series view)
	Period    Period     // as the table's
	Detail    string     // accepted as the table's, and ignored: every chart draws the scope total (Q8)
}

// ParseChartsQuery reads the query string of GET /api/charts. A parameter
// outside chartParams is unknown_field (in name order, before anything
// else); the others are read as ParseQuery reads them (bad_type,
// out_of_range, bad_date).
func ParseChartsQuery(values url.Values) (ChartsQuery, error) {
	var v httpx.Validator
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		v.Check(slices.Contains(chartParams, name), name, httpx.IssueUnknownField, messages.InvalidData())
	}
	if err := v.Err(); err != nil {
		return ChartsQuery{}, err
	}
	q, err := ParseQuery(values)
	if err != nil {
		return ChartsQuery{}, err
	}
	return ChartsQuery{
		View: q.View, FarmID: q.FarmID, SectionID: q.SectionID, SeriesID: q.SeriesID, CycleID: q.CycleID,
		Tab: q.Tab, Period: q.Period, Detail: q.Detail,
	}, nil
}

// Validate checks q with the table's rules (TableQuery.Validate: ids per
// view, period, cycleId and detail as the table takes them), and adds:
//   - views report-feed and report-production have no charts → out_of_range on view;
//   - tab=rezumat → out_of_range on tab (its chart is the summary's readout);
//   - the farm and section views need a tab (their table default is Rezumat)
//     → required on tab; the series view defaults to pasari.
func (q ChartsQuery) Validate(v *httpx.Validator) {
	invalid := messages.InvalidData()
	if q.View == viewReportFeed || q.View == viewReportProduction {
		v.Add(paramView, httpx.IssueOutOfRange, invalid)
		return
	}
	tq := q.table()
	tq.Detail = q.Detail // checked as the table checks it, then ignored
	tq.Validate(v)
	switch {
	case q.Tab == tabRezumat:
		v.Add(paramTab, httpx.IssueOutOfRange, invalid)
	case q.Tab == "" && (q.View == viewFarm || q.View == viewSection):
		v.Add(paramTab, httpx.IssueRequired, invalid)
	}
}

// table is q as a table query (the view's scope over its whole period), the
// detail dropped: charts draw the scope total.
func (q ChartsQuery) table() TableQuery {
	return TableQuery{
		View: q.View, FarmID: q.FarmID, SectionID: q.SectionID, SeriesID: q.SeriesID, CycleID: q.CycleID,
		Tab: q.Tab, Period: q.Period,
	}
}
