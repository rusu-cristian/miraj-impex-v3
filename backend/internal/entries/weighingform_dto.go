package entries

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Query parameters of GET /api/forms/weighing besides farmId and date.
const (
	paramSectionID = "sectionId"
	paramSex       = "sex"
)

// WeighingFormResponse is GET /api/forms/weighing (§7.8, M9 form state): the
// farm, the day with its SAPT, the lock, the sections to pick from and, once
// a section is picked, the selection with its guide, its previous weighing
// and the weighing already on the key.
type WeighingFormResponse struct {
	Farm         WeighingFormFarm      `json:"farm"`
	Date         timex.Day             `json:"date"`
	SAPT         *int                  `json:"sapt"` // null without a cycle on the day
	LockedReason *string               `json:"lockedReason"`
	Sections     []WeighingFormSection `json:"sections"`
	Selected     *WeighingSelected     `json:"selected"` // null until a section is picked
	AsOf         timex.LocalTime       `json:"asOf"`
}

// WeighingFormFarm names the form's farm.
type WeighingFormFarm struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// WeighingFormSection is a leaf section of the farm: its sexes (those with
// birds at the start or the end of the day) and its birds at the end of it.
type WeighingFormSection struct {
	SectionID uuid.UUID          `json:"sectionId"`
	Code      string             `json:"code"`
	HallCode  string             `json:"hallCode"`
	Sexes     []dbq.Sex          `json:"sexes"`
	Alive     httpx.SexPair[int] `json:"alive"`
}

// WeighingSelected is the picked section × sex. SexFixed is true when the
// section holds one sex only (then SexHint says so, S8).
type WeighingSelected struct {
	SectionID uuid.UUID          `json:"sectionId"`
	Sex       dbq.Sex            `json:"sex"`
	SexFixed  bool               `json:"sexFixed"`
	SexHint   *string            `json:"sexHint"`
	Alive     int                `json:"alive"`
	Guide     *WeighingFormGuide `json:"guide"`     // null without a guide figure
	GuideLine *string            `json:"guideLine"` // null without a cycle on the day
	Previous  *WeighingPrevious  `json:"previous"`
	Existing  *WeighingExisting  `json:"existing"`
}

// WeighingFormGuide is the guide's weight at the end of week Week (= SAPT − 1).
type WeighingFormGuide struct {
	Week int     `json:"week"`
	G    num.Num `json:"g"`
}

// WeighingPrevious is the latest earlier weighing of the key's section × sex
// within the cycle.
type WeighingPrevious struct {
	Date       timex.Day `json:"date"`
	AvgWeightG num.Num   `json:"avgWeightG"`
	Label      string    `json:"label"`
}

// WeighingExisting is the live weighing already on the key. Author and At are
// null for the imported one.
type WeighingExisting struct {
	EntryID uuid.UUID               `json:"entryId"`
	Author  *string                 `json:"author"`
	At      *timex.LocalTime        `json:"at"`
	Note    string                  `json:"note"`
	Values  WeighingExistingValues  `json:"values"`
	Actions WeighingExistingActions `json:"actions"`
}

// WeighingExistingValues are the saved values, as the PUT sends them back.
type WeighingExistingValues struct {
	AvgWeightG    num.Num  `json:"avgWeightG"`
	CvPct         *num.Num `json:"cvPct"`
	UniformityPct *num.Num `json:"uniformityPct"`
	SampleSize    *int32   `json:"sampleSize"`
}

// WeighingExistingActions are what the caller may do with the weighing.
type WeighingExistingActions struct {
	Edit    bool `json:"edit"`
	Correct bool `json:"correct"`
}
