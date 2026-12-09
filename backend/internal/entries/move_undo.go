package entries

import (
	"context"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// undoText is what an undo of a two-farm or free-text update names of its
// entry: the Jurnal name, the audit and live record type, the live sections.
type undoText struct {
	Summary  string
	Record   string
	Sections []string
}

// planUndoMove is the undo of an update of a move entry (a Transfer, a Vânzare;
// M7-D8): planUndoUpdate with the kind's diff and Toast. The entry goes back as
// the update's old_values hold it (undoWrites, and the buyer and note of a
// sale), §6.1 is re-checked on the pairs that go down (ActionDelete), the cycles
// are reconciled (M7-D3), and the answer names the farm's birds at the end of
// today. diff gives the changed values old → new; toast names them; text is the
// entry's Jurnal name, record type and sections.
func planUndoMove(ctx context.Context, tx *ChangeTx, before updateSnapshot, text undoText,
	diff func(old, new StoredEntry) []fieldDiff, toast func([]fieldDiff) string) (Saved, error) {
	e := tx.Entry
	if err := checkMoverKind(tx); err != nil {
		return Saved{}, err
	}
	now, err := tx.Stored(ctx)
	if err != nil {
		return Saved{}, err
	}
	w := undoWrites(now.Rows, before.Snapshot)
	target := StoredEntry{Kind: e.Kind, FarmID: e.FarmID, Date: e.Date, Rows: before.Snapshot, Buyer: before.Buyer, Note: before.Note}
	diffs := diff(now, target)

	f := rowFigures{birds: moveOf(now.Rows.BirdEvents, before.BirdEvents)}
	if err := readAlive(ctx, tx, &f, w.birds()); err != nil {
		return Saved{}, err
	}
	if err := w.apply(ctx, tx); err != nil {
		return Saved{Restored: w.restore}, err
	}
	if err := writeFreeText(ctx, tx, now, before.Buyer, before.Note); err != nil {
		return Saved{}, err
	}
	ref, err := tx.UpdateHeader(ctx, e.VersionAt, before.Corrected)
	if err != nil {
		return Saved{}, err
	}
	refusals, err := negativeRefusals(ctx, tx, f.birds, messages.ActionDelete)
	if err != nil {
		return Saved{}, err
	}
	if len(f.birds.pairs) > 0 { // M7-D3: the cycles the undone birds change (the runner writes them)
		_, cycleRefusals, err := tx.Reconcile(ctx, e.FarmIDs(), e.Date, messages.ActionDelete)
		if err != nil {
			return Saved{}, err
		}
		refusals = append(refusals, cycleRefusals...)
	}
	if len(refusals) > 0 {
		return Saved{}, httpx.RefusedWith(refusals, nil)
	}

	at := timex.At(tx.Now)
	_, alive, _ := f.farmMoved(e.FarmID)
	events := []live.Event{live.EntryUpdated(live.EntryPayload{
		EntryID: e.ID, Kind: e.Kind, FarmIDs: e.FarmIDs(), Dates: []timex.Day{e.Date}, Sections: text.Sections,
		RecordTypes: []string{text.Record}, Author: &tx.Principal.Name, At: at, Summary: text.Summary, Corrected: before.Corrected,
	})}
	return Saved{
		Response: EntryWriteResponse{Entry: ref, Warnings: []httpx.Warning{}, Toast: toast(diffs), Alive: &alive, AsOf: at},
		Audit: audit.Row{
			SameDayAuthor: true, RecordTypes: []string{text.Record}, Summary: &text.Summary, Changes: fieldChanges(diffs),
			OldValues: updateSnapshot{Snapshot: now.Rows, Corrected: e.Corrected, Buyer: now.Buyer, Note: now.Note}, NewValues: before,
		},
		Events: append(events, f.countsEvent(e)...),
	}, nil
}
