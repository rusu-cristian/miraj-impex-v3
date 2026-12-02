package farms

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Wire types of the Jurnal (SPEC §7.5; plan M6-D9, Q10). Lists are never
// nil. No field carries a price, for any role: a delivery row names its kg
// only (D200, the M9 carry-forward).

// JournalResponse is GET /api/farms/{id}/journal: a page of rows, newest
// first, and the cursor of the next page ("Mai vechi"), null when no older
// row exists.
type JournalResponse struct {
	Rows       []JournalRow    `json:"rows"`
	NextCursor *string         `json:"nextCursor"`
	AsOf       timex.LocalTime `json:"asOf"`
}

// JournalRow is one save (an entry) or one cycle mark.
//
// An entry row has entryId, the entry kind, its creation instant (`at`;
// null for an imported entry, whose creation instant is the import's), the
// author (null for an imported entry, with source "migration") and its
// actions. A cycle row has kind "cycle", cycleId and cycleMark "start" |
// "end", at, author and corrected null and no actions.
type JournalRow struct {
	EntryID   *uuid.UUID        `json:"entryId,omitzero"`
	CycleID   *uuid.UUID        `json:"cycleId,omitzero"`
	Kind      string            `json:"kind"`
	CycleMark string            `json:"cycleMark,omitzero"`
	At        *timex.LocalTime  `json:"at"`
	Date      timex.Day         `json:"date"`
	SAPT      *int              `json:"sapt"`
	Author    *string           `json:"author"`
	Source    dbq.RecordSource  `json:"source,omitzero"`
	Summary   string            `json:"summary"`
	Figures   JournalFigures    `json:"figures"`
	Sections  []string          `json:"sections"`
	Corrected *JournalCorrected `json:"corrected"`
	Actions   *JournalActions   `json:"actions,omitzero"`
}

// JournalFigures are a row's figures for this farm: F and M the signed Σ
// qty of its bird rows per sex (present when the save has a row of that
// sex), eggs Σ of its egg rows, kg the feed save's or the delivery's kg,
// weight the weighing's mean per sex.
type JournalFigures struct {
	F      *int           `json:"F,omitzero"`
	M      *int           `json:"M,omitzero"`
	Eggs   *int           `json:"eggs,omitzero"`
	Kg     *num.Num       `json:"kg,omitzero"`
	Weight *JournalWeight `json:"weight,omitzero"`
}

// JournalWeight is a weighing's mean weight in g per weighed sex.
type JournalWeight struct {
	F *num.Num `json:"F,omitzero"`
	M *num.Num `json:"M,omitzero"`
}

// JournalCorrected is the "corectat" tag: who made the save's latest
// correction and when, as GET /api/entries/{id} names it (M5 COR-1: an
// update by someone else than the author on the creation day, not undone).
type JournalCorrected struct {
	By string          `json:"by"`
	At timex.LocalTime `json:"at"`
}

// JournalActions are the caller's actions on the save (§3.2 via
// entries.Actions): edit = without a Motiv (the author, the creation day);
// correct = with a Motiv (manager on own farms, owner); delete = either.
type JournalActions struct {
	Edit    bool `json:"edit"`
	Correct bool `json:"correct"`
	Delete  bool `json:"delete"`
}

// The kind and marks of a cycle row.
const (
	JournalKindCycle = "cycle"
	CycleMarkStart   = "start"
	CycleMarkEnd     = "end"
)
