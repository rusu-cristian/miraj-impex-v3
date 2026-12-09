package history

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// Query parameters of GET /api/audit.
const (
	paramPeriod  = "period"
	paramUserID  = "userId"
	paramFarmID  = "farmId"
	paramTypes   = "types"
	paramEntryID = "entryId"
	paramCursor  = "cursor"
	paramLimit   = "limit"
)

// Paging (M9 Q14).
const (
	DefaultLimit = 50
	MaxLimit     = 100
	// maxWeeks bounds `weeks:n` (ten years); a larger n is out_of_range.
	maxWeeks = 520
	// periodAll is the `period` value of the whole history.
	periodAll = "all"
)

// recordTypes are the S17 record-type ids in the order of the chips.
var recordTypes = []string{
	"mortalitate", "sacrificare", "eroare_sexare", "transfer", "populare", "vanzare",
	"hrana", "livrare", "pret", "cantarire", "oua", "ciclu", "setari",
}

// Query is a GET /api/audit request. Period.Kind is calc.PeriodWeeks (the
// default, 4), calc.PeriodInterval or "all". With EntryID the period is
// ignored (the whole history of that record).
type Query struct {
	Period  calc.Period
	UserID  *uuid.UUID
	FarmID  *uuid.UUID
	EntryID *uuid.UUID
	Types   []string // nil = every type
	Cursor  *Cursor
	Limit   int // 0 = DefaultLimit
}

// parseQuery reads the query string. Every problem is a 400 VALIDATION issue
// (the §7.0a codes): an unknown parameter → unknown_field (in name order), a
// repeated one, an id that is no uuid, a bad cursor or limit → bad_type, a
// limit outside 1–MaxLimit, an unknown record type or a `period` that is not
// weeks:n, interval:a,b or all → out_of_range.
func parseQuery(values url.Values) (Query, error) {
	var v httpx.Validator
	q := Query{Period: calc.Period{Kind: calc.PeriodWeeks, Weeks: 4}}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		switch name {
		case paramPeriod, paramUserID, paramFarmID, paramTypes, paramEntryID, paramCursor, paramLimit:
		default:
			v.Add(name, httpx.IssueUnknownField, messages.InvalidData())
		}
	}
	one := func(name string) (string, bool) {
		vals, ok := values[name]
		if !ok {
			return "", false
		}
		return vals[0], v.Check(len(vals) == 1, name, httpx.IssueBadType, messages.InvalidData())
	}
	id := func(name string, dst **uuid.UUID) {
		if s, ok := one(name); ok {
			u, err := uuid.Parse(s)
			if v.Check(err == nil, name, httpx.IssueBadType, messages.InvalidData()) {
				*dst = &u
			}
		}
	}
	if s, ok := one(paramPeriod); ok {
		q.Period = parsePeriod(&v, s)
	}
	id(paramUserID, &q.UserID)
	id(paramFarmID, &q.FarmID)
	id(paramEntryID, &q.EntryID)
	if s, ok := one(paramTypes); ok {
		ids := strings.Split(s, ",")
		if v.Check(slices.ContainsFunc(ids, func(t string) bool { return t != "" }), paramTypes, httpx.IssueOutOfRange, messages.InvalidData()) {
			for _, t := range ids {
				v.Check(slices.Contains(recordTypes, t), paramTypes, httpx.IssueOutOfRange, messages.InvalidData())
			}
			q.Types = ids
		}
	}
	if s, ok := one(paramCursor); ok {
		c, err := ParseCursor(s)
		if v.Check(err == nil, paramCursor, httpx.IssueBadType, messages.InvalidData()) {
			q.Cursor = &c
		}
	}
	if s, ok := one(paramLimit); ok {
		n, err := strconv.Atoi(s)
		if v.Check(err == nil, paramLimit, httpx.IssueBadType, messages.InvalidData()) &&
			v.Check(n >= 1 && n <= MaxLimit, paramLimit, httpx.IssueOutOfRange, messages.InvalidData()) {
			q.Limit = n
		}
	}
	return q, v.Err()
}

// parsePeriod reads `period`: "all", or calc.ParsePeriod's weeks:n and
// interval:a,b ("cycle" has no meaning here: out_of_range).
func parsePeriod(v *httpx.Validator, s string) calc.Period {
	if s == periodAll {
		return calc.Period{Kind: periodAll}
	}
	p := calc.ParsePeriod(v, paramPeriod, s)
	switch {
	case p.Kind == calc.PeriodCycle:
		v.Add(paramPeriod, httpx.IssueOutOfRange, messages.InvalidData())
		return calc.Period{}
	case p.Kind == calc.PeriodWeeks && p.Weeks > maxWeeks:
		v.Add(paramPeriod, httpx.IssueOutOfRange, messages.InvalidData())
		return calc.Period{}
	}
	return p
}
