package export

import (
	"net/url"
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
)

const (
	paramFarmID  = "farmId"
	paramCycleID = "cycleId"
	paramPeriod  = "period"
	farmIDAll    = "all"
)

// reportQuery is the query of a report export: the report route's own
// parameters (farmId, cycleId for Producție, period), as its route reads them.
type reportQuery struct {
	farmID  *uuid.UUID
	cycleID *uuid.UUID
	period  calc.Period
}

// parseReportQuery reads the query of GET /api/export/production (cycleId
// allowed, farmId a uuid) and GET /api/export/feed (no cycleId, farmId "all",
// a uuid or absent), as the report routes do (§7.11, §7.12). A `format`
// parameter is optional and must be xlsx. Every problem is a 400 VALIDATION
// issue: an unknown parameter → unknown_field (in name order), a repeated or
// malformed one → bad_type.
func parseReportQuery(values url.Values, production bool) (reportQuery, error) {
	var v httpx.Validator
	var q reportQuery
	invalid := messages.InvalidData()
	known := []string{paramFarmID, paramPeriod, paramFormat}
	if production {
		known = append(known, paramCycleID)
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		v.Check(slices.Contains(known, name), name, httpx.IssueUnknownField, invalid)
	}
	single := func(name string) (string, bool) {
		vals, ok := values[name]
		return func() string {
			if len(vals) > 0 {
				return vals[0]
			}
			return ""
		}(), ok && v.Check(len(vals) == 1, name, httpx.IssueBadType, invalid)
	}
	if s, ok := single(paramFormat); ok {
		v.Check(s == formatXLSX, paramFormat, httpx.IssueOutOfRange, invalid)
	}
	for _, f := range []struct {
		name string
		dst  **uuid.UUID
		all  bool
	}{{paramFarmID, &q.farmID, !production}, {paramCycleID, &q.cycleID, false}} {
		s, ok := single(f.name)
		if !ok || (f.all && s == farmIDAll) {
			continue
		}
		id, err := uuid.Parse(s)
		if v.Check(err == nil, f.name, httpx.IssueBadType, invalid) {
			*f.dst = &id
		}
	}
	if s, ok := single(paramPeriod); ok {
		q.period = calc.ParsePeriod(&v, paramPeriod, s)
	}
	return q, v.Err()
}

func (q reportQuery) production() reports.ProductionQuery {
	return reports.ProductionQuery{FarmID: q.farmID, CycleID: q.cycleID, Period: q.period}
}
