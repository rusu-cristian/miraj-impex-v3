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

// WeighingValues is a Cântărire of one section × sex and day (§7.8): the
// create's body without WriteMeta, and what PUT sends back for a weighing
// (M9-D5). CV, uniformity and sample size are optional (D95); a null is an
// empty value.
type WeighingValues struct {
	FarmID        uuid.UUID `json:"farmId"`
	Date          timex.Day `json:"date"`
	SectionID     uuid.UUID `json:"sectionId"`
	Sex           dbq.Sex   `json:"sex"`
	AvgWeightG    *num.Num  `json:"avgWeightG"`
	CvPct         *num.Num  `json:"cvPct"`
	UniformityPct *num.Num  `json:"uniformityPct"`
	SampleSize    *num.Num  `json:"sampleSize"`
}

// WeighingCreateRequest is the body of POST /api/entries/weighing (§7.8):
// the values with the create's WriteMeta.
type WeighingCreateRequest struct {
	httpx.WriteMeta // clientRequestId, source, voiceTranscript, voiceToken, dryRun
	WeighingValues
}

// WeighingRefs is what the level-1 check of a weighing needs from the
// database (§7.0b): the farm's sections with their codes and leaf flag.
type WeighingRefs struct {
	Sections map[uuid.UUID]SaleSectionRef
}

// Bounds of a weighing (§4.8, W2, W3, A13).
var (
	weighingAvgMin    = decimal.NewFromInt(1)
	weighingAvgMax    = decimal.NewFromInt(10000)
	weighingPctMin    = decimal.Zero
	weighingPctMax    = decimal.NewFromInt(100)
	weighingSampleMax = decimal.NewFromInt(100000)
)

// Validate is the level-1 check of a weighing (§7.0b, M9-D3): the WriteMeta
// fields; farmId, date, sectionId (a leaf section of this farm) and sex (F or
// M); W2 avgWeightG required, 1–10 000, at most one decimal (numeric(7,1));
// W3 cvPct and uniformityPct 0–100, at most two decimals; A13 sampleSize a
// whole number 1–100 000. The section checks need refs and are skipped when
// farmId is missing (its own issue says so).
func (r WeighingCreateRequest) Validate(v *httpx.Validator, refs WeighingRefs) {
	ValidateWriteMeta(v, r.WriteMeta)
	v.Check(r.FarmID != uuid.Nil, "farmId", httpx.IssueRequired, messages.InvalidData())
	v.Check(!r.Date.IsZero(), "date", httpx.IssueRequired, messages.InvalidData())
	r.WeighingValues.validate(v, refs, r.FarmID != uuid.Nil)
}

// validate checks the values after the farm: the same rules for a create and
// for the PUT of a weighing (T9).
func (r WeighingValues) validate(v *httpx.Validator, refs WeighingRefs, farmKnown bool) {
	sec, isSection := refs.Sections[r.SectionID]
	switch {
	case r.SectionID == uuid.Nil:
		v.Add("sectionId", httpx.IssueRequired, messages.InvalidData())
	case farmKnown && (!isSection || !sec.Leaf):
		v.Add("sectionId", httpx.IssueOutOfRange, messages.InvalidData())
	}
	sexOK := r.Sex == dbq.SexF || r.Sex == dbq.SexM
	switch {
	case r.Sex == "":
		v.Add("sex", httpx.IssueRequired, messages.InvalidData())
	case !sexOK:
		v.Add("sex", httpx.IssueOutOfRange, messages.InvalidData())
	}

	switch {
	case r.AvgWeightG == nil:
		v.Add("avgWeightG", httpx.IssueRequired, messages.WeighingWeightRequired())
	default:
		g := r.AvgWeightG.Decimal()
		if g.LessThan(weighingAvgMin) || g.GreaterThan(weighingAvgMax) {
			v.Add("avgWeightG", httpx.IssueOutOfRange, messages.WeighingWeightRequired())
		} else if !g.Equal(g.Round(1)) { // numeric(7,1) would round it silently
			v.Add("avgWeightG", httpx.IssueOutOfRange, messages.InvalidData())
		}
	}
	for _, p := range []struct {
		path  string
		val   *num.Num
		field messages.WeighField
	}{
		{"cvPct", r.CvPct, messages.WeighCV},
		{"uniformityPct", r.UniformityPct, messages.WeighUniformity},
	} {
		if p.val == nil {
			continue
		}
		pct := p.val.Decimal()
		switch {
		case pct.LessThan(weighingPctMin) || pct.GreaterThan(weighingPctMax):
			msg := messages.InvalidData() // the W3 sentence names the section and sex
			if isSection && sexOK {
				msg = messages.WeighingPctOutOfRange(sec.Code, r.Sex, p.field, pct)
			}
			v.Add(p.path, httpx.IssueOutOfRange, msg)
		case !pct.Equal(pct.Round(2)): // numeric(5,2)
			v.Add(p.path, httpx.IssueOutOfRange, messages.InvalidData())
		}
	}
	if r.SampleSize != nil {
		n := r.SampleSize.Decimal()
		switch {
		case n.LessThan(decimal.NewFromInt(1)):
			v.Add("sampleSize", httpx.IssueOutOfRange, messages.WeighingSampleTooSmall())
		case n.GreaterThan(weighingSampleMax) || !n.IsInteger():
			v.Add("sampleSize", httpx.IssueOutOfRange, messages.InvalidData())
		}
	}
}

// WeighingResponse is the 201 body of a weighing save (§7.8, M9-D3): the
// entry, the comparison with the guide, the W4 warning, the Toast and asOf.
type WeighingResponse struct {
	Entry      httpx.EntryRef      `json:"entry"`
	Comparison *WeighingComparison `json:"comparison"` // null when no cycle contains the date
	Warnings   []httpx.Warning     `json:"warnings"`
	Toast      string              `json:"toast"`
	AsOf       timex.LocalTime     `json:"asOf"`
}

// WeighingComparison is the weighing against the guide's weight at the end of
// SAPT − 1 (§5.10, D157). GuideG, DiffPct and Status are null without a guide
// figure; DiffPct is rounded to 2 decimals (the messages show 1).
type WeighingComparison struct {
	SAPT      int      `json:"sapt"`
	GuideWeek int      `json:"guideWeek"`
	GuideG    *num.Num `json:"guideG"`
	DiffPct   *num.Num `json:"diffPct"`
	Status    *string  `json:"status"`
}

// weighingAuditRow is the audit new_values of a weighing save (and the old
// and new values of its corrections): the row under the section's code.
type weighingAuditRow struct {
	Section       string   `json:"section"`
	Sex           dbq.Sex  `json:"sex"`
	AvgWeightG    num.Num  `json:"avgWeightG"`
	CvPct         *num.Num `json:"cvPct"`
	UniformityPct *num.Num `json:"uniformityPct"`
	SampleSize    *num.Num `json:"sampleSize"`
}
