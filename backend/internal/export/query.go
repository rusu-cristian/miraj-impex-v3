package export

import (
	"net/url"
	"slices"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

const (
	paramFormat = "format"
	formatXLSX  = "xlsx"
)

// pagingParams are GET /api/table's paging parameters: an export has every
// week of the period, so they are unknown here.
var pagingParams = []string{"before", "count", "sapt", "fromSapt"}

// parsePageQuery reads the query of GET /api/export (§7.14): the table
// parameters as periodtable parses and validates them, the required
// format=xlsx, and none of the paging parameters. Every problem is a 400
// VALIDATION issue: format missing, repeated or other than xlsx →
// out_of_range / bad_type; a paging parameter → unknown_field; a view other
// than farm, section or series → out_of_range.
func parsePageQuery(values url.Values) (periodtable.TableQuery, error) {
	var v httpx.Validator
	rest := url.Values{}
	for name, vals := range values {
		switch {
		case name == paramFormat:
			v.Check(len(vals) == 1, paramFormat, httpx.IssueBadType, messages.InvalidData())
			v.Check(len(vals) == 1 && vals[0] == formatXLSX, paramFormat, httpx.IssueOutOfRange, messages.InvalidData())
		case slices.Contains(pagingParams, name):
			v.Add(name, httpx.IssueUnknownField, messages.InvalidData())
		default:
			rest[name] = vals
		}
	}
	if _, ok := values[paramFormat]; !ok {
		v.Add(paramFormat, httpx.IssueOutOfRange, messages.InvalidData())
	}
	if err := v.Err(); err != nil {
		return periodtable.TableQuery{}, err
	}
	q, err := periodtable.ParseQuery(rest)
	if err != nil {
		return periodtable.TableQuery{}, err
	}
	if err := httpx.Validate(q); err != nil {
		return periodtable.TableQuery{}, err
	}
	if !slices.Contains([]string{"farm", "section", "series"}, q.View) {
		return periodtable.TableQuery{}, httpx.Validation(httpx.Issue{
			Path: "view", Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	}
	return q, nil
}
