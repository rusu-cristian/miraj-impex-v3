package entries

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Introdus azi record-type ids (S17 ids, §7.8 "type"), in display order.
const (
	TodayMortality = "mortalitate"
	TodayEggs      = "oua"
	TodayFeed      = "hrana"
	TodayWeighing  = "cantarire"
	TodayTransfer  = "transfer"
	TodaySale      = "vanzare"
	TodayDelivery  = "livrare"
)

// todayTypeOrder is the order of the groups of a farm (M9-D6).
var todayTypeOrder = []string{TodayMortality, TodayEggs, TodayFeed, TodayWeighing, TodayTransfer, TodaySale, TodayDelivery}

// TodayResponse is GET /api/entries/today (§7.8, M9-D6, S15). Sub is null
// and Empty is the empty sentence when Groups is empty. No lei for any role.
type TodayResponse struct {
	Sub    *string         `json:"sub"`
	Note   string          `json:"note"`
	Until  string          `json:"until"`
	Groups []TodayGroup    `json:"groups"`
	Empty  *string         `json:"empty"`
	AsOf   timex.LocalTime `json:"asOf"`
}

// TodayGroup is the caller's saves of one record type at one farm today. Its
// Title is prefixed with the farm's name when the caller has several farms
// (D99). Acasă carries the same groups (M9-D10).
type TodayGroup struct {
	Type  string      `json:"type"`
	Farm  TodayFarm   `json:"farm"`
	Title string      `json:"title"`
	Saves []TodaySave `json:"saves"`
}

// TodayFarm names the farm of a group.
type TodayFarm struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// TodaySave is one save in a group, newest first: its head line and its rows.
type TodaySave struct {
	EntryID uuid.UUID  `json:"entryId"`
	Kind    string     `json:"kind"`
	Head    string     `json:"head"`
	Rows    []TodayRow `json:"rows"`
}

// TodayRow is one record of a save. SectionID is the target of a per-row
// delete (DELETE /api/entries/{id} with sectionId: a Mortalitate row's
// compartment, an Ouă row's hall), null when the whole save is deleted.
// Lamp is "abatere" or null. CanEdit and CanDelete are the entry's Editable
// action (the author, on the creation day).
type TodayRow struct {
	EntryID    uuid.UUID        `json:"entryId"`
	SectionID  *uuid.UUID       `json:"sectionId"`
	Label      string           `json:"label"`
	Meta       *string          `json:"meta"`
	Lamp       *string          `json:"lamp"`
	CanEdit    bool             `json:"canEdit"`
	CanDelete  bool             `json:"canDelete"`
	Until      string           `json:"until"`
	ModifiedAt *timex.LocalTime `json:"modifiedAt"`
}
