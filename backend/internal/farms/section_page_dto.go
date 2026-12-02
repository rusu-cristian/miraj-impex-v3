package farms

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Wire types of GET /api/sections/{id}/page (§7.3 "the same for a
// compartment or a hall", plan M6-D10, Q12, proposed). Lists are never nil.

// SectionPageResponse is the section or hall page header (S5): the farm
// header, the section, the shown cycle and the scope's count. There is no
// track (S5 has none); newCycle and changeGuide are always false (they are
// farm actions).
type SectionPageResponse struct {
	Farm    PageFarm      `json:"farm"`
	Section SectionHeader `json:"section"`
	// Cycle is the farm's shown cycle (cycleId, else the open one, else the
	// latest); null when the farm never had one.
	Cycle *PageCycle `json:"cycle"`
	// Alive is the scope's count at the end of the shown cycle's last day
	// (a hall sums its compartments); null without a cycle or for a cycle
	// without a flock count.
	Alive *httpx.SexPair[int] `json:"alive"`
	// EmptySince is the day the scope's count went to 0, present while it is
	// 0 at the end of the shown cycle's last day and that day is inside the
	// cycle ("goală din 14.11").
	EmptySince *timex.Day      `json:"emptySince,omitzero"`
	Cycles     []CycleItem     `json:"cycles"` // the farm's, newest first
	Actions    Actions         `json:"actions"`
	Tabs       []string        `json:"tabs"`
	AsOf       timex.LocalTime `json:"asOf"`
}

// Section kinds (Q12).
const (
	SectionKindHall        = "hall"        // a section with compartments
	SectionKindCompartment = "compartment" // a section of a hall
	SectionKindSection     = "section"     // a section without parent or compartments
)

// SectionHeader is the shown section: its kind, its hall (a compartment's;
// null otherwise), its compartments (a hall's, retired ones included, in
// tree order; [] otherwise) and whether it is retired (still served).
type SectionHeader struct {
	ID           uuid.UUID    `json:"id"`
	Code         string       `json:"code"`
	Kind         string       `json:"kind"`
	Hall         *SectionRef  `json:"hall"`
	Compartments []SectionRef `json:"compartments"`
	Retired      bool         `json:"retired"`
}

// SectionRef names a section.
type SectionRef struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
}
