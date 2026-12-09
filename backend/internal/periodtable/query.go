package periodtable

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// Query parameter names of GET /api/table, in §7.4 order.
const (
	paramView      = "view"
	paramFarmID    = "farmId"
	paramSectionID = "sectionId"
	paramSeriesID  = "seriesId"
	paramCycleID   = "cycleId"
	paramTab       = "tab"
	paramPeriod    = "period"
	paramDetail    = "detail"
	paramTypes     = "types"
	paramGrain     = "grain"
	paramBefore    = "before"
	paramCount     = "count"
	paramSapt      = "sapt"
	paramFromSapt  = "fromSapt"
)

var params = []string{
	paramView, paramFarmID, paramSectionID, paramSeriesID, paramCycleID, paramTab, paramPeriod,
	paramDetail, paramTypes, paramGrain, paramBefore, paramCount, paramSapt, paramFromSapt,
}

// ParseQuery reads the query string of GET /api/table (§7.4) into a
// TableQuery. It checks each parameter on its own; Validate then checks what
// M2 serves and how the parameters go together. Every problem is a 400
// VALIDATION issue named by its parameter (M2 D2, the §7.0a codes):
//   - an unknown parameter → unknown_field (in name order, first);
//   - a repeated parameter, a malformed uuid, a non-integer or a malformed
//     period → bad_type; an interval day that is not a date → bad_date;
//   - a chip outside §7.4's list, a period kind other than cycle, weeks or
//     interval, weeks < 1, an interval that starts after it ends, and
//     before, count, sapt or fromSapt < 1 → out_of_range.
//
// Integers are read as int32 (§7.0a); a larger one is out_of_range. An
// absent parameter keeps its zero value (Count 0 = calc.DefaultPageWeeks).
func ParseQuery(values url.Values) (TableQuery, error) {
	var v httpx.Validator
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		v.Check(slices.Contains(params, name), name, httpx.IssueUnknownField, messages.InvalidData())
	}

	p := queryParser{v: &v, values: values}
	var q TableQuery
	q.View, _ = p.single(paramView)
	q.FarmID = p.uuid(paramFarmID)
	q.SectionID = p.uuid(paramSectionID)
	q.SeriesID = p.uuid(paramSeriesID)
	q.CycleID = p.uuid(paramCycleID)
	q.Tab, _ = p.single(paramTab)
	if s, ok := p.single(paramPeriod); ok {
		q.Period = Period(calc.ParsePeriod(p.v, paramPeriod, s))
	}
	q.Detail, _ = p.single(paramDetail)
	if s, ok := p.single(paramTypes); ok {
		q.Types = p.types(s)
	}
	q.Grain, _ = p.single(paramGrain)
	q.Before = p.positive(paramBefore)
	if c := p.positive(paramCount); c != nil {
		q.Count = *c
	}
	q.Sapt = p.positive(paramSapt)
	q.FromSapt = p.positive(paramFromSapt)
	return q, v.Err()
}

// Validate checks the parsed query against what is served (M2 D2, M3 D11,
// M6 T3) and how the parameters combine. Everything outside that is
// out_of_range on its parameter; a missing view or id is required:
//   - view farm (S4): a farmId, no sectionId or seriesId; tab rezumat
//     (default), pasari, hrana, greutate or productie; detail farm, or halls
//     and sections on a tab other than Rezumat (Rezumat has no detail groups);
//   - view section (S5): a sectionId, no farmId, seriesId or detail; tabs as
//     the farm view;
//   - view series (S3, Q7): a seriesId, no farmId or sectionId; every tab but
//     Rezumat (default pasari); no period, cycleId or detail (S3 has no
//     FilterBar: the period is the whole series);
//   - view report-feed (Consum): a farmId, no sectionId or seriesId; it
//     ignores tab (§7.4) and takes neither detail nor types;
//   - view report-production (S14): as report-feed (farmId, no detail or types, tab ignored);
//   - grain must be day or week;
//   - sapt opens one week, so it goes with neither before nor fromSapt.
//
// tab=productie on a growth cycle needs the cycle: Build refuses it
// (ErrTabNotForCycle).
func (q TableQuery) Validate(v *httpx.Validator) {
	invalid := messages.InvalidData()
	served := []string{viewFarm, viewSection, viewSeries, viewReportFeed, viewReportProduction}
	if q.View == "" {
		v.Add(paramView, httpx.IssueRequired, invalid)
	} else {
		v.Check(slices.Contains(served, q.View), paramView, httpx.IssueOutOfRange, invalid)
	}
	tabOK := q.Tab == "" || slices.Contains(tabNames, q.Tab)
	switch q.View {
	case viewFarm, viewReportFeed, viewReportProduction:
		v.Check(q.FarmID != nil, paramFarmID, httpx.IssueRequired, invalid)
		v.Check(q.SectionID == nil, paramSectionID, httpx.IssueOutOfRange, invalid)
		v.Check(q.SeriesID == nil, paramSeriesID, httpx.IssueOutOfRange, invalid)
	case viewSection:
		v.Check(q.SectionID != nil, paramSectionID, httpx.IssueRequired, invalid)
		v.Check(q.FarmID == nil, paramFarmID, httpx.IssueOutOfRange, invalid)
		v.Check(q.SeriesID == nil, paramSeriesID, httpx.IssueOutOfRange, invalid)
	case viewSeries:
		v.Check(q.SeriesID != nil, paramSeriesID, httpx.IssueRequired, invalid)
		v.Check(q.FarmID == nil, paramFarmID, httpx.IssueOutOfRange, invalid)
		v.Check(q.SectionID == nil, paramSectionID, httpx.IssueOutOfRange, invalid)
		v.Check(q.CycleID == nil, paramCycleID, httpx.IssueOutOfRange, invalid)
		tabOK = tabOK && q.Tab != tabRezumat
		v.Check(q.Period.Kind == "", paramPeriod, httpx.IssueOutOfRange, invalid)
	}
	switch q.View {
	case viewReportFeed, viewReportProduction:
		v.Check(q.Detail == "", paramDetail, httpx.IssueOutOfRange, invalid)
		v.Check(q.Types == nil, paramTypes, httpx.IssueOutOfRange, invalid)
	case viewFarm:
		v.Check(tabOK, paramTab, httpx.IssueOutOfRange, invalid)
		detailed := q.Detail == detailHalls || q.Detail == detailSections
		v.Check(q.Detail == "" || q.Detail == detailFarm || (detailed && q.Tab != "" && q.Tab != tabRezumat),
			paramDetail, httpx.IssueOutOfRange, invalid)
	default:
		v.Check(tabOK, paramTab, httpx.IssueOutOfRange, invalid)
		v.Check(q.Detail == "", paramDetail, httpx.IssueOutOfRange, invalid)
	}
	v.Check(q.Grain == "" || q.Grain == grainDay || q.Grain == grainWeek, paramGrain, httpx.IssueOutOfRange, invalid)
	v.Check(q.Sapt == nil || (q.Before == nil && q.FromSapt == nil), paramSapt, httpx.IssueOutOfRange, invalid)
}

// queryParser reads single parameters, recording issues on v.
type queryParser struct {
	v      *httpx.Validator
	values url.Values
}

// single is the one value of parameter name, false when it is absent or
// repeated (a bad_type issue).
func (p queryParser) single(name string) (string, bool) {
	vals, ok := p.values[name]
	if !ok {
		return "", false
	}
	if !p.v.Check(len(vals) == 1, name, httpx.IssueBadType, messages.InvalidData()) {
		return "", false
	}
	return vals[0], true
}

func (p queryParser) uuid(name string) *uuid.UUID {
	s, ok := p.single(name)
	if !ok {
		return nil
	}
	id, err := uuid.Parse(s)
	if !p.v.Check(err == nil, name, httpx.IssueBadType, messages.InvalidData()) {
		return nil
	}
	return &id
}

// positive is an integer parameter ≥ 1, nil when absent or invalid.
func (p queryParser) positive(name string) *int {
	s, ok := p.single(name)
	if !ok {
		return nil
	}
	n, ok := p.int(name, s)
	if !ok {
		return nil
	}
	return &n
}

// int reads s as an int32 ≥ 1: bad_type when it is not an integer,
// out_of_range when it is < 1 or beyond int32.
func (p queryParser) int(name, s string) (int, bool) {
	n, err := strconv.ParseInt(s, 10, 32)
	if errors.Is(err, strconv.ErrRange) {
		p.v.Add(name, httpx.IssueOutOfRange, messages.InvalidData())
		return 0, false
	}
	if !p.v.Check(err == nil, name, httpx.IssueBadType, messages.InvalidData()) {
		return 0, false
	}
	if !p.v.Check(n >= 1, name, httpx.IssueOutOfRange, messages.InvalidData()) {
		return 0, false
	}
	return int(n), true
}

// types reads the comma list of chips; each must be a §7.4 chip.
func (p queryParser) types(s string) []string {
	out := []string{}
	for chip := range strings.SplitSeq(s, ",") {
		if !p.v.Check(slices.Contains(Chips, chip), paramTypes, httpx.IssueOutOfRange, messages.InvalidData()) {
			return nil
		}
		if !slices.Contains(out, chip) {
			out = append(out, chip)
		}
	}
	return out
}
