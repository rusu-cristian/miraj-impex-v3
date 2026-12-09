package entries

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// TransferValues is a Transfer's values (§6.5, M7-D5): the date, the Din
// section (the one birds leave), the În section (the one they enter) and the
// hens F and roosters M moved. A missing count is 0.
type TransferValues struct {
	Date          timex.Day `json:"date"`
	FromSectionID uuid.UUID `json:"fromSectionId"`
	ToSectionID   uuid.UUID `json:"toSectionId"`
	F             *num.Num  `json:"F"`
	M             *num.Num  `json:"M"`
}

// TransferCreateRequest is the body of POST /api/entries/transfer: the
// Transfer's values with the create's WriteMeta.
type TransferCreateRequest struct {
	httpx.WriteMeta // clientRequestId, source, voice fields, dryRun
	TransferValues
}

// TransferSection is one section a Transfer names, as the level-1 and level-2
// checks read it: its farm and name, its code, whether it is a compartment
// (a hall has child sections) and whether it is retired.
type TransferSection struct {
	ID       uuid.UUID
	FarmID   uuid.UUID
	FarmName string
	Code     string
	Leaf     bool
	Retired  bool
}

// TransferRefs is what the level-1 check of a Transfer needs from the
// database (§7.0b): the two sections it names, keyed by id. An id that is not
// a section is absent.
type TransferRefs struct {
	Sections map[uuid.UUID]TransferSection
}

// farmsOf are the distinct farms of the named sections that exist, in the
// order they are named (Din first). A section that is absent adds no farm.
func (r TransferRefs) farmsOf(from, to uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	for _, id := range []uuid.UUID{from, to} {
		sec, ok := r.Sections[id]
		if !ok {
			continue
		}
		seen := false
		for _, f := range out {
			seen = seen || f == sec.FarmID
		}
		if !seen {
			out = append(out, sec.FarmID)
		}
	}
	return out
}

// Validate is the level-1 check of a Transfer create (§7.0b, M7-D5): the
// WriteMeta fields, then the values in document order. Required: date and both
// sections. An unknown section is bad_type on its path. Din and În must be two
// different compartments that are not retired (TransferPickHint), and the
// counts must not both be 0 (TransferPickHint on F). Each count is an integer
// ≥ 0 within int32 (the Z2 sentence with the Din code).
func (r TransferCreateRequest) Validate(v *httpx.Validator, refs TransferRefs) {
	ValidateWriteMeta(v, r.WriteMeta)
	v.Check(!r.Date.IsZero(), "date", httpx.IssueRequired, messages.InvalidData())
	v.Check(r.FromSectionID != uuid.Nil, "fromSectionId", httpx.IssueRequired, messages.InvalidData())
	v.Check(r.ToSectionID != uuid.Nil, "toSectionId", httpx.IssueRequired, messages.InvalidData())
	from, fromOK := refs.Sections[r.FromSectionID]
	to, toOK := refs.Sections[r.ToSectionID]
	if r.FromSectionID != uuid.Nil {
		v.Check(fromOK, "fromSectionId", httpx.IssueBadType, messages.InvalidData())
	}
	if r.ToSectionID != uuid.Nil {
		v.Check(toOK, "toSectionId", httpx.IssueBadType, messages.InvalidData())
	}
	if fromOK && toOK {
		switch {
		case r.FromSectionID == r.ToSectionID:
			v.Add("toSectionId", httpx.IssueOutOfRange, messages.TransferPickHint())
		case !from.Leaf || from.Retired:
			v.Add("fromSectionId", httpx.IssueOutOfRange, messages.TransferPickHint())
		case !to.Leaf || to.Retired:
			v.Add("toSectionId", httpx.IssueOutOfRange, messages.TransferPickHint())
		}
	}
	if total := sumOf(r.F, r.M); total.IsZero() {
		v.Add("F", httpx.IssueOutOfRange, messages.TransferPickHint())
	}
	for _, c := range []struct {
		path string
		sex  dbq.Sex
		n    *num.Num
	}{{"F", dbq.SexF, r.F}, {"M", dbq.SexM, r.M}} {
		if c.n == nil {
			continue
		}
		msg := messages.InvalidData() // the Z2 sentence names the Din section
		if fromOK {
			msg = messages.NotAnInteger(from.Code, c.sex)
		}
		x := c.n.Decimal()
		switch {
		case !x.IsInteger():
			v.Add(c.path, httpx.IssueNotInteger, msg)
		case x.IsNegative():
			v.Add(c.path, httpx.IssueOutOfRange, msg)
		case x.GreaterThan(int32Max):
			v.Add(c.path, httpx.IssueOutOfRange, messages.InvalidData())
		}
	}
}

// sumOf adds the counts, a missing one as 0.
func sumOf(ns ...*num.Num) decimal.Decimal {
	total := decimal.Zero
	for _, n := range ns {
		if n != nil {
			total = total.Add(n.Decimal())
		}
	}
	return total
}

// count is the typed count of a sex, 0 when missing.
func (v TransferValues) count(sex dbq.Sex) int {
	n := v.F
	if sex == dbq.SexM {
		n = v.M
	}
	if n == nil {
		return 0
	}
	return int(n.Decimal().IntPart())
}
