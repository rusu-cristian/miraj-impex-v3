package history

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Response is GET /api/audit (SPEC §7.10, M9-D7). Every list is non-nil, so
// none is ever the JSON null. `asOf` is the clock's instant of the read.
type Response struct {
	Period Period          `json:"period"`
	Sub    string          `json:"sub"`
	Banner *string         `json:"banner"` // the one-record view only
	Chips  []Chip          `json:"chips"`
	Users  []UserOption    `json:"users"`
	Farms  []FarmOption    `json:"farms"`
	Rows   []Row           `json:"rows"`
	Total  int64           `json:"total"`
	Next   *string         `json:"next"` // the cursor of the next page, null at the end
	AsOf   timex.LocalTime `json:"asOf"`
}

// Period is the window the list covers: kind "weeks" (calendar days, ending
// today), "interval" or "all" (the whole history, also the one-record view),
// with the days it spans and their label ("22.10–18.11.2026").
type Period struct {
	Kind  string    `json:"kind"`
	Weeks int       `json:"weeks,omitzero"`
	From  timex.Day `json:"from"`
	To    timex.Day `json:"to"`
	Label string    `json:"label"`
}

// Chip is a record-type filter: the S17 id and its label.
type Chip struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

// UserOption is an option of the "Utilizator" filter.
type UserOption struct {
	ID    uuid.UUID `json:"id"`
	Label string    `json:"label"`
}

// FarmOption is an option of the farm filter.
type FarmOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Row is one change of Istoric (§7.10). It never carries the stored old or
// new snapshots, only the `changes` pairs.
type Row struct {
	ID              int64           `json:"id"`
	At              timex.LocalTime `json:"at"`
	User            *RowUser        `json:"user"` // null for a system row
	Action          string          `json:"action"`
	ActionLabel     string          `json:"actionLabel"`
	EntryID         *uuid.UUID      `json:"entryId"`
	Summary         *string         `json:"summary"`
	RecordDate      *timex.Day      `json:"recordDate"`
	Sapt            *int            `json:"sapt"`
	Farm            string          `json:"farm"`
	Changes         []Change        `json:"changes"`
	Reason          *string         `json:"reason"`
	Source          string          `json:"source"`
	VoiceTranscript *string         `json:"voiceTranscript"`
	Link            *string         `json:"link"`
}

// RowUser is the author of a row.
type RowUser struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// Change is one old → new pair of a row: the stored audit.Change without its
// section, sex and field.
type Change struct {
	Key string      `json:"key"`
	Old audit.Value `json:"old"`
	New audit.Value `json:"new"`
}
