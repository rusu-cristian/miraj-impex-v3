package entries

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// SaleValues are the values of a Vânzare (§6.6, §7.8, M7-D6): one farm and
// day, the buyer and the note, and the birds sold per leaf section.
type SaleValues struct {
	FarmID uuid.UUID `json:"farmId"`
	Date   timex.Day `json:"date"`
	Buyer  *string   `json:"buyer"` // trimmed; "" = none; at most 120 characters
	Note   *string   `json:"note"`  // trimmed; "" = none; at most 500 characters
	Rows   []SaleRow `json:"rows"`
}

// SaleRow is one section of a sale: the birds sold per sex. A sex without a
// count (or with 0) writes no row.
type SaleRow struct {
	SectionID uuid.UUID `json:"sectionId"`
	F         *num.Num  `json:"F"`
	M         *num.Num  `json:"M"`
}

// SaleCreateRequest is the body of POST /api/entries/sale (§6.6, §7.8): the
// values with the create's WriteMeta, and confirmEmptiesFarm, the caller's
// confirmation that the sale empties the farm (Q6).
type SaleCreateRequest struct {
	httpx.WriteMeta // clientRequestId, source, voiceTranscript, voiceToken, dryRun
	SaleValues
	ConfirmEmptiesFarm bool `json:"confirmEmptiesFarm"`
}

// SaleRefs is what the level-1 check of a sale needs from the database: the
// farm's sections, each with its code, whether it is a leaf and whether it is
// retired. An unknown farm is 404 (SaleRefs in service.go), so the map is
// never read for one.
type SaleRefs struct {
	Sections map[uuid.UUID]SaleSectionRef
}

// SaleSectionRef is one section of SaleRefs.
type SaleSectionRef struct {
	Code    string
	Leaf    bool
	Retired bool
}

// Bounds of a sale's free text (§6.6): the buyer at most 120 characters, the
// note at most 500, both counted after trimming.
const (
	saleBuyerMax = 120
	saleNoteMax  = 500
)

// trimmedOrNil is s trimmed, nil when absent or blank.
func trimmedOrNil(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

// buyer is the request's buyer trimmed, nil when absent or blank.
func (v SaleValues) buyer() *string { return trimmedOrNil(v.Buyer) }

// note is the request's note trimmed, nil when absent or blank.
func (v SaleValues) note() *string { return trimmedOrNil(v.Note) }

// Validate is the level-1 check of a sale (§7.0b, M7-D6) in document order: the
// WriteMeta fields; farmId and date required; rows required, then per row:
// sectionId required, a leaf of this farm, not retired, once in the list
// (out_of_range on rows[i].sectionId); per sex the count integral, ≥ 0 and
// within int32 (the Z2 sentence with the section's code); then, when no row
// carries a count above 0, the Vânzare's "Scrie câte vinzi" on rows; finally
// the buyer at most 120 and the note at most 500 characters after trimming.
// The section checks need refs; they are skipped when farmId is missing (its
// own issue says so).
func (r SaleCreateRequest) Validate(v *httpx.Validator, refs SaleRefs) {
	ValidateWriteMeta(v, r.WriteMeta)
	v.Check(r.FarmID != uuid.Nil, "farmId", httpx.IssueRequired, messages.InvalidData())
	v.Check(!r.Date.IsZero(), "date", httpx.IssueRequired, messages.InvalidData())
	if v.Check(len(r.Rows) > 0, "rows", httpx.IssueRequired, messages.InvalidData()) {
		r.validateRows(v, refs)
	}
	if b := r.buyer(); b != nil {
		v.Check(utf8.RuneCountInString(*b) <= saleBuyerMax, "buyer", httpx.IssueTooLong, messages.InvalidData())
	}
	if n := r.note(); n != nil {
		v.Check(utf8.RuneCountInString(*n) <= saleNoteMax, "note", httpx.IssueTooLong, messages.InvalidData())
	}
}

// validateRows is the per-row part of SaleCreateRequest.Validate.
func (r SaleCreateRequest) validateRows(v *httpx.Validator, refs SaleRefs) {
	known := r.FarmID != uuid.Nil
	seen := make(map[uuid.UUID]bool, len(r.Rows))
	positive := false
	for i, row := range r.Rows {
		path := "rows[" + strconv.Itoa(i) + "]"
		sec, ok := refs.Sections[row.SectionID]
		switch {
		case row.SectionID == uuid.Nil:
			v.Add(path+".sectionId", httpx.IssueRequired, messages.InvalidData())
		case known && (!ok || !sec.Leaf || sec.Retired):
			v.Add(path+".sectionId", httpx.IssueOutOfRange, messages.InvalidData())
		case seen[row.SectionID]:
			v.Add(path+".sectionId", httpx.IssueOutOfRange, messages.InvalidData())
		}
		seen[row.SectionID] = true
		for _, c := range []struct {
			sex dbq.Sex
			n   *num.Num
		}{{dbq.SexF, row.F}, {dbq.SexM, row.M}} {
			if c.n == nil {
				continue
			}
			x := c.n.Decimal()
			if x.IsPositive() {
				positive = true
			}
			msg := messages.InvalidData() // Z2 names the section and sex
			if ok {
				msg = messages.NotAnInteger(sec.Code, c.sex)
			}
			p := path + "." + string(c.sex)
			switch {
			case !x.IsInteger():
				v.Add(p, httpx.IssueNotInteger, msg)
			case x.IsNegative():
				v.Add(p, httpx.IssueOutOfRange, msg)
			case x.GreaterThan(int32Max):
				v.Add(p, httpx.IssueOutOfRange, messages.InvalidData())
			}
		}
	}
	if !positive {
		v.Add("rows", httpx.IssueOutOfRange, messages.SaleNothing())
	}
}

// saleAuditValues is a Vânzare's audit new_values (M7-D6): the values with the
// section codes, the buyer and the note as written.
type saleAuditValues struct {
	FarmID uuid.UUID      `json:"farmId"`
	Date   timex.Day      `json:"date"`
	Buyer  *string        `json:"buyer"`
	Note   *string        `json:"note"`
	Rows   []saleAuditRow `json:"rows"`
}

// saleAuditRow is one section of saleAuditValues: the counts written (a sex
// with no row is left out).
type saleAuditRow struct {
	SectionID uuid.UUID `json:"sectionId"`
	Section   string    `json:"section"`
	F         *int      `json:"F,omitzero"`
	M         *int      `json:"M,omitzero"`
}
