package farms

import (
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// cycleReasonMax is the most characters a trimmed Motiv of a manual cycle may
// have (§6.4 C3, the cycle_manual_reason_ck limit of 200).
const cycleReasonMax = 200

// CycleNewRequest is the body of POST /api/farms/{id}/cycles (§7.9, M7-D9):
// the start date, the guide of the new cycle (null or absent: none), the
// series (absent: the open cycle's, D201), the Motiv and dryRun.
type CycleNewRequest struct {
	Date     *timex.Day `json:"date"`
	GuideID  *uuid.UUID `json:"guideId"`
	SeriesID *uuid.UUID `json:"seriesId"`
	Reason   *string    `json:"reason"`
	DryRun   bool       `json:"dryRun"`
}

// reason is the request's Motiv trimmed ("" when absent).
func (r CycleNewRequest) reason() string {
	if r.Reason == nil {
		return ""
	}
	return strings.TrimSpace(*r.Reason)
}

// Validate is the level-1 check of a manual cycle (§7.0b): the date is
// required; the Motiv is required with the §7.9 sentence and at most 200
// characters. The level-2 checks run in the transaction.
func (r CycleNewRequest) Validate(v *httpx.Validator) {
	v.Check(r.Date != nil, "date", httpx.IssueRequired, messages.InvalidData())
	switch reason := r.reason(); {
	case reason == "":
		v.Add("reason", httpx.IssueRequired, messages.CycleReasonMissing())
	case utf8.RuneCountInString(reason) > cycleReasonMax:
		v.Add("reason", httpx.IssueTooLong, messages.ReasonTooLong(utf8.RuneCountInString(reason), cycleReasonMax))
	}
}

// SeriesRef names a series: { id, name }.
type SeriesRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// CycleNewCycle is the cycle a manual start opened (201, §7.9).
type CycleNewCycle struct {
	ID        uuid.UUID `json:"id"`
	Series    SeriesRef `json:"series"`
	StartDate timex.Day `json:"startDate"`
	Sapt      int       `json:"sapt"`
	Guide     *GuideRef `json:"guide"`
}

// ClosedCycle is the open cycle a manual start closed: its end is the day
// before the new start (§6.4 C4).
type ClosedCycle struct {
	ID      uuid.UUID `json:"id"`
	EndDate timex.Day `json:"endDate"`
}

// CycleNewResponse is the 201 of POST /api/farms/{id}/cycles (M7-D9). closed is
// null when the farm had no open cycle.
type CycleNewResponse struct {
	Cycle   CycleNewCycle    `json:"cycle"`
	Closed  *ClosedCycle     `json:"closed"`
	Effects []entries.Effect `json:"effects"`
	Toast   string           `json:"toast"`
	AsOf    timex.LocalTime  `json:"asOf"`
}

// cycleStartOld and cycleStartNew are the audit row's old_values and
// new_values of a cycle_start (M7-D9). old_values name the closed cycle, or
// null on both when the farm had no open cycle.
type cycleStartOld struct {
	ClosedCycleID *uuid.UUID `json:"closedCycleId"`
	EndDate       *timex.Day `json:"endDate"`
}

type cycleStartNew struct {
	CycleID   uuid.UUID  `json:"cycleId"`
	SeriesID  uuid.UUID  `json:"seriesId"`
	StartDate timex.Day  `json:"startDate"`
	GuideID   *uuid.UUID `json:"guideId"`
}
