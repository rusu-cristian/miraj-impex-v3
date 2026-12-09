package entries

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The cycle side of a bird write (§6.4, plan M7-D3): Tx.Reconcile runs
// ledger.ReconcileCycles for the write's farms, the runner writes one audit
// row and one live event per change after the save's own, and a dry run
// previews the changes as effect lines (§7.8).

// cycleDates is a cycle's dates as its audit row's old_values and new_values.
// A change that does not carry the cycle's start (close, move_end, reopen)
// leaves StartDate null.
type cycleDates struct {
	StartDate *timex.Day `json:"startDate"`
	EndDate   *timex.Day `json:"endDate"`
}

// cycleEntity is the audit entity of a cycle row.
const cycleEntity = "cycle"

// Reconcile runs ledger.ReconcileCycles for each farm of the write, in the
// given order, from the day from, and collects the changes on the Tx for the
// runner (M7-D3). action names the write in its refusal. A cycle that cannot be
// reopened (*ledger.ReopenBlockedError) and a cycle that would overlap a later
// one (ledger.ErrCycleOverlap) each become one refusal and no error: the
// refusal's text is messages.CycleReopenBlocked / messages.CycleOverlap
// (*proposed*, M7 Q2). The planner refuses before it writes, so that farm's
// cycles are unchanged; the caller's write is refused and rolls back. Any other
// error is returned.
func (t *Tx) Reconcile(ctx context.Context, farms []uuid.UUID, from timex.Day, action messages.CountAction) ([]ledger.CycleChange, []httpx.Refusal, error) {
	var changes []ledger.CycleChange
	for _, farm := range farms {
		cs, err := ledger.ReconcileCycles(ctx, t.Tx, farm, from, t.Today)
		var blocked *ledger.ReopenBlockedError
		switch {
		case errors.As(err, &blocked):
			return nil, []httpx.Refusal{{Message: messages.CycleReopenBlocked(action, blocked.SeriesName, blocked.FarmName, blocked.NextStart)}}, nil
		case errors.Is(err, ledger.ErrCycleOverlap):
			return nil, []httpx.Refusal{{Message: messages.CycleOverlap(action)}}, nil
		case err != nil:
			return nil, nil, err
		}
		changes = append(changes, cs...)
	}
	t.cycles = append(t.cycles, changes...)
	return changes, nil, nil
}

// writeCycleAudit writes one audit row per cycle change of a write (M7-D3):
// a system row (no user), entity "cycle", the Jurnal summary of the change
// (Q2 e). It runs after the save's own audit row.
func writeCycleAudit(ctx context.Context, q *dbq.Queries, changes []ledger.CycleChange, now time.Time) error {
	for _, c := range changes {
		if err := audit.Write(ctx, q, cycleAuditRow(c, now)); err != nil {
			return err
		}
	}
	return nil
}

// cycleAuditRow is the audit row of one cycle change (M7-D3, Q2 e):
// open → cycle_auto_open, close / move_end / remove → cycle_auto_close,
// reopen → cycle_reopen; the old and new dates of the cycle.
func cycleAuditRow(c ledger.CycleChange, now time.Time) audit.Row {
	var (
		action  dbq.AuditAction
		summary string
		old     any
		neu     any
	)
	date := c.Date
	switch c.Kind {
	case ledger.CycleOpen:
		action, summary = dbq.AuditActionCycleAutoOpen, messages.JournalCycleStart(c.SeriesName)
		neu = cycleDates{StartDate: &date}
	case ledger.CycleClose, ledger.CycleMoveEnd:
		action, summary = dbq.AuditActionCycleAutoClose, messages.JournalCycleEnd(c.SeriesName)
		old, neu = cycleDates{EndDate: c.OldEnd}, cycleDates{EndDate: &date}
	case ledger.CycleReopen:
		action, summary = dbq.AuditActionCycleReopen, messages.JournalCycleReopened(c.SeriesName)
		old, neu = cycleDates{EndDate: c.OldEnd}, cycleDates{}
	case ledger.CycleRemove:
		action, summary = dbq.AuditActionCycleAutoClose, messages.JournalCycleRemoved(c.SeriesName)
		old = cycleDates{StartDate: &date, EndDate: c.OldEnd}
	}
	return audit.Row{
		At: now, Action: action, Entity: cycleEntity, EntityID: c.CycleID,
		RecordTypes: []string{"ciclu"}, FarmIDs: []uuid.UUID{c.FarmID}, RecordDate: &date,
		Summary: &summary, OldValues: old, NewValues: neu,
	}
}

// cycleEvents is one live event per cycle change of a write, after the save's
// own events (M7-D3).
func cycleEvents(changes []ledger.CycleChange) []live.Event {
	out := make([]live.Event, 0, len(changes))
	for _, c := range changes {
		out = append(out, cycleEvent(c))
	}
	return out
}

// cycleEvent is the live event of one cycle change (§9): open → cycle.opened;
// close, move_end, remove → cycle.closed; reopen → cycle.reopened.
func cycleEvent(c ledger.CycleChange) live.Event {
	typ := live.TypeCycleClosed
	switch c.Kind {
	case ledger.CycleOpen:
		typ = live.TypeCycleOpened
	case ledger.CycleReopen:
		typ = live.TypeCycleReopened
	}
	return live.CycleEvent(typ, live.CyclePayload{
		CycleID: c.CycleID, FarmID: c.FarmID, SeriesID: c.SeriesID, Date: c.Date, Sapt: c.SAPT,
	})
}

// cycleEffects are the effect lines of a dry run's cycle changes (§7.8): a
// close, an open, a reopen and a removed auto cycle each get one; a move of
// the end has none.
func cycleEffects(changes []ledger.CycleChange) []Effect {
	var out []Effect
	for _, c := range changes {
		switch c.Kind {
		case ledger.CycleClose:
			out = append(out, Effect{Farm: c.FarmName, Line: messages.EffectCycleClosed(c.FarmName, c.SAPT), Sub: messages.EffectFarmToZero(), Cycle: "close"})
		case ledger.CycleOpen:
			out = append(out, Effect{Farm: c.FarmName, Line: messages.EffectCycleNew(c.FarmName, c.SAPT), Sub: messages.EffectFarmWasEmpty(), Cycle: "open"})
		case ledger.CycleReopen:
			out = append(out, Effect{Farm: c.FarmName, Line: messages.EffectCycleReopened(c.FarmName, c.SAPT), Sub: messages.EffectFarmNotZero(), Cycle: "open"})
		case ledger.CycleRemove:
			out = append(out, Effect{Farm: c.FarmName, Line: messages.EffectCycleRemoved(c.FarmName, c.SAPT), Sub: messages.EffectFarmStaysEmpty(), Cycle: "close"})
		}
	}
	return out
}

// cycleLines is the effect line of each cycle effect of changes, for the
// previews whose effects are lines (correction and delete).
func cycleLines(changes []ledger.CycleChange) []string {
	out := []string{}
	for _, e := range cycleEffects(changes) {
		out = append(out, e.Line)
	}
	return out
}
