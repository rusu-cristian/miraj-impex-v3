package entries

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The answers of a two-farm write, a Transfer or a Vânzare (§7.8, M7-D5,
// D6): the 201 of a save, and the 200 of a dry run.

// MoveWriteResponse is the 201 of a Transfer or a Vânzare save (M7-D5, D6).
// Sections is the Transfer's (Din then În, before and after) and is omitted
// for a Vânzare; Alive is the Vânzare farm's birds at the end of today and is
// omitted for a Transfer.
type MoveWriteResponse struct {
	Entry    httpx.EntryRef      `json:"entry"`
	Effects  []Effect            `json:"effects"`
	Sections []MoveSection       `json:"sections,omitzero"`
	Warnings []httpx.Warning     `json:"warnings"`
	Toast    string              `json:"toast"`
	Alive    *httpx.SexPair[int] `json:"alive,omitzero"`
	AsOf     timex.LocalTime     `json:"asOf"`
}

// MoveSection is one section a move changes: its code, its farm's name, and
// its birds at the end of the entry date before and after the move.
type MoveSection struct {
	Code   string             `json:"code"`
	Farm   string             `json:"farm"`
	Before httpx.SexPair[int] `json:"before"`
	After  httpx.SexPair[int] `json:"after"`
}

// MoveDryRun is the 200 of a dry run of a Transfer or a Vânzare (M7-D5, D6):
// what the save would do. Confirm is the Dialog a Vânzare that empties its farm
// needs before the save (Q6), omitted otherwise.
type MoveDryRun struct {
	Effects  []Effect        `json:"effects"`
	Sections []MoveSection   `json:"sections,omitzero"`
	Warnings []httpx.Warning `json:"warnings"`
	Refusals []httpx.Refusal `json:"refusals"`
	Confirm  *httpx.Dialog   `json:"confirm,omitzero"`
}

// NewMoveDryRun is a MoveDryRun whose nil effects, warnings and refusals are
// empty lists ([] in JSON). A nil sections list stays nil: it is omitted.
func NewMoveDryRun(effects []Effect, sections []MoveSection, warnings []httpx.Warning, refusals []httpx.Refusal, confirm *httpx.Dialog) MoveDryRun {
	if effects == nil {
		effects = []Effect{}
	}
	if warnings == nil {
		warnings = []httpx.Warning{}
	}
	if refusals == nil {
		refusals = []httpx.Refusal{}
	}
	return MoveDryRun{Effects: effects, Sections: sections, Warnings: warnings, Refusals: refusals, Confirm: confirm}
}

// MoveFarm is a farm a move touches, for its effect lines: its name, whether
// it lost its birds (the Vânzare or the Transfer out emptied it, the "rămân"
// line), its birds at the end of the entry date after the move, and its
// series' SAPT on that date.
type MoveFarm struct {
	ID    uuid.UUID
	Name  string
	Lost  bool
	After calc.PerSex[int]
	SAPT  int
}

// moveFarmEffects are the effect lines of a move, one group per farm in
// order (§7.8, S9, S10): a farm with a cycle change gets that change's effects
// (cycleEffects); a farm without one says its cycle continues, with the birds
// left when it lost some ("Ciclul la Hîrbovăț continuă, sapt. 59" and
// "rămân ♀ 12 561 · ♂ 794").
//
// It is named moveFarmEffects because moveEffects is the Zilnic correction's
// preview (update.go).
func moveFarmEffects(farms []MoveFarm, changes []ledger.CycleChange) []Effect {
	out := []Effect{}
	for _, f := range farms {
		var own []ledger.CycleChange
		for _, c := range changes {
			if c.FarmID == f.ID {
				own = append(own, c)
			}
		}
		if len(own) > 0 {
			out = append(out, cycleEffects(own)...)
			continue
		}
		e := Effect{Farm: f.Name, Line: messages.EffectCycleContinues(f.Name, f.SAPT), Cycle: "continue"}
		if f.Lost {
			e.Sub = messages.EffectRemaining(f.After.F, f.After.M)
		}
		out = append(out, e)
	}
	return out
}
