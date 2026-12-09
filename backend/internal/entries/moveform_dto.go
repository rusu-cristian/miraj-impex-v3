package entries

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Wire types of GET /api/forms/transfer and GET /api/forms/sale (§7.8, plan
// M7 Q14, proposed). Counts are at the end of the date; an empty list is [],
// never null.

// TransferFormResponse is the Transfer form state on a date: the caller's
// farms in bootstrap order.
type TransferFormResponse struct {
	Date  timex.Day          `json:"date"`
	Farms []TransferFormFarm `json:"farms"`
	AsOf  timex.LocalTime    `json:"asOf"`
}

// TransferFormFarm is one farm of the Transfer form. Cycle is null on a day
// no cycle contains (Empty then says why); Sections are every active leaf
// section in tree order, with birds or not.
type TransferFormFarm struct {
	Farm         FormFarm           `json:"farm"`
	Cycle        *MoveFormCycle     `json:"cycle"`
	Empty        *DailyFormEmpty    `json:"empty"`
	LockedReason *string            `json:"lockedReason"`
	Alive        httpx.SexPair[int] `json:"alive"`
	Sections     []MoveFormSection  `json:"sections"`
}

// MoveFormCycle is the cycle of a Transfer farm that contains the date.
type MoveFormCycle struct {
	ID        uuid.UUID `json:"id"`
	Series    string    `json:"series"`
	StartDate timex.Day `json:"startDate"`
	SAPT      int       `json:"sapt"`
}

// MoveFormSection is one compartment of a form: its id, code, hall code and
// the birds alive at the end of the date.
type MoveFormSection struct {
	SectionID uuid.UUID          `json:"sectionId"`
	Code      string             `json:"code"`
	HallCode  string             `json:"hallCode"`
	Alive     httpx.SexPair[int] `json:"alive"`
}

// SaleFormResponse is the Vânzare form state of a farm on a date. Sections
// are the active compartments with birds at the end of the date; Summary is
// the farm hint (S10); EmptyHalls as the Zilnic form.
type SaleFormResponse struct {
	Farm         FormFarm           `json:"farm"`
	Date         timex.Day          `json:"date"`
	SAPT         *int               `json:"sapt"`  // null without a cycle on the date
	Cycle        *FormCycle         `json:"cycle"` // the cycle that contains the date
	Empty        *DailyFormEmpty    `json:"empty"` // present only when no cycle contains the date
	LockedReason *string            `json:"lockedReason"`
	Summary      string             `json:"summary"`
	Alive        httpx.SexPair[int] `json:"alive"`
	Sections     []MoveFormSection  `json:"sections"`
	EmptyHalls   []FormEmptyHall    `json:"emptyHalls"`
	AsOf         timex.LocalTime    `json:"asOf"`
}
