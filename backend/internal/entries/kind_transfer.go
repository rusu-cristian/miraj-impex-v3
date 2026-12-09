package entries

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// transferKind is the Transfer kind's adapter (kindAdapter, ARC-1, M7-D5): the
// bird rows of a transfer, one out of Din (− count) and one into În (+ count)
// per sex. Its PUT is transfer_update.go (T9), its undo of an update
// move_undo.go (T9).
type transferKind struct{}

// load reads the live bird rows of the entry (tree order) and checks that they
// are a transfer's shape (transferOf). Any other shape is ErrKindNotServed: the
// entry's routes answer 404 (Q7). Sections are Din, then În.
func (transferKind) load(ctx context.Context, q *dbq.Queries, s *StoredEntry) error {
	rows, err := q.EntryBirdRows(ctx, s.ID)
	if err != nil {
		return fmt.Errorf("entries: bird rows of %s: %w", s.ID, err)
	}
	secs := map[uuid.UUID]EntrySection{}
	for _, b := range rows {
		s.Rows.BirdEvents = append(s.Rows.BirdEvents, SnapshotBird{
			ID: b.ID, SectionID: b.SectionID, Section: b.Code, Sex: b.Sex, Type: b.Type, Qty: b.Qty,
			CullReason: b.CullReason,
		})
		secs[b.SectionID] = EntrySection{ID: b.SectionID, Code: b.Code, HallCode: b.HallCode, Retired: b.Retired}
	}
	mv, ok := transferOf(s.Rows.BirdEvents)
	if !ok {
		return fmt.Errorf("%w: transfer shape", ErrKindNotServed)
	}
	s.addSection(secs[mv.Din])
	s.addSection(secs[mv.To])
	return nil
}

func (transferKind) values(s StoredEntry) any { return s.Transfer() }

// update is the PUT of a transfer (transfer_update.go).
func (transferKind) update(h *Handler, w http.ResponseWriter, r *http.Request, p auth.Principal, t updateTarget) (Result, error) {
	return h.updateTransfer(w, r, p, t)
}

// undoUpdate is the undo of a transfer's PUT (planUndoMove): the update's
// old_values must be a transfer's shape, else 409 STALE.
func (transferKind) undoUpdate(ctx context.Context, tx *ChangeTx, before updateSnapshot) (Saved, error) {
	mv, ok := transferOf(before.BirdEvents)
	if !ok {
		return Saved{}, httpx.Stale()
	}
	from, to, err := transferFarmNames(ctx, tx.Q, tx.Entry)
	if err != nil {
		return Saved{}, err
	}
	text := undoText{Summary: transferJournal(tx.Entry, mv, from, to), Record: recordTypeTransfer, Sections: []string{mv.DinCode, mv.ToCode}}
	return planUndoMove(ctx, tx, before, text, transferDiff, fieldsUndone)
}

// createUndoStale: a transfer's audit rows name every change of it.
func (transferKind) createUndoStale(Snapshot) bool { return false }

// section: a transfer is deleted whole.
func (transferKind) section(StoredEntry, uuid.UUID) (Snapshot, error) {
	return Snapshot{}, badSection()
}

// removalEffect: the Transfer Dialog sentence (§6.15): the counts moved and
// the two sections, the author and the time of the entry.
func (transferKind) removalEffect(c rowsText) string {
	mv, _ := transferOf(c.Rows.BirdEvents) // the live rows passed the shape check (load)
	from, to := transferLabels(c, mv)
	return messages.TransferDeleteEffect(c.Info.Author, c.Entry.CreatedAt, countOf0(mv.F), countOf0(mv.M), from, to)
}

func (transferKind) removalToast(c rowsText) string {
	if c.Undo {
		return messages.TransferUndone(c.Entry.Date)
	}
	mv, _ := transferOf(c.Rows.BirdEvents)
	from, to := transferLabels(c, mv)
	return messages.TransferDeleted(c.Entry.Date, countOf0(mv.F), countOf0(mv.M), from, to)
}

func (transferKind) restoreToast(c rowsText) string {
	mv, _ := transferOf(c.Rows.BirdEvents)
	from, to := transferLabels(c, mv)
	return messages.TransferRestored(c.Entry.Date, countOf0(mv.F), countOf0(mv.M), from, to)
}

// summary is the Jurnal name of the transfer: "Transfer · H7.2 → H7.1" within
// a farm, "Transfer · Telița → Hîrbovăț · 2 secțiuni" between farms (as the
// create's summary).
func (transferKind) summary(c rowsText) string {
	mv, _ := transferOf(c.Rows.BirdEvents)
	if sameTransferFarm(c) {
		return messages.JournalTransfer([]string{mv.DinCode}, []string{mv.ToCode})
	}
	return messages.JournalTransferFarms(c.farmName(c.Entry.FarmID), c.farmName(transferPeer(c.Entry)), 2)
}

// holderMessage: a transfer row has no unique key; the generic sentence.
func (transferKind) holderMessage(dbq.EntryRestoreHolderRow, timex.Day) string {
	return messages.EntryAlreadySaved()
}

// Transfer is a transfer entry's rows as TransferValues: the date, the Din
// and În sections and the counts moved per sex (nil for a sex without a row).
func (s StoredEntry) Transfer() TransferValues {
	v := TransferValues{Date: s.Date}
	mv, ok := transferOf(s.Rows.BirdEvents)
	if !ok {
		return v
	}
	v.FromSectionID, v.ToSectionID = mv.Din, mv.To
	v.F, v.M = numOfCount(mv.F), numOfCount(mv.M)
	return v
}

// transferMove is a transfer's rows as its values and texts name them (M7-D5):
// the section the birds leave (Din) and the one they enter (În), with the
// codes, and the count moved per sex (nil for a sex without a row).
type transferMove struct {
	Din, To         uuid.UUID
	DinCode, ToCode string
	F, M            *int
}

// transferOf reads birds as one transfer (M7-D5): exactly one section whose
// rows are all negative (Din) and one whose rows are all positive (În), two
// different sections; every row of type transfer; per sex either no row or
// exactly one row on each side with the În row's qty = −the Din row's qty. Any
// other shape is ok == false.
func transferOf(birds []SnapshotBird) (transferMove, bool) {
	var out, in []SnapshotBird
	for _, b := range birds {
		if b.Type != dbq.BirdEventTypeTransfer || b.Qty == 0 {
			return transferMove{}, false
		}
		if b.Qty < 0 {
			out = append(out, b)
		} else {
			in = append(in, b)
		}
	}
	if len(out) == 0 || len(in) == 0 {
		return transferMove{}, false
	}
	mv := transferMove{Din: out[0].SectionID, DinCode: out[0].Section, To: in[0].SectionID, ToCode: in[0].Section}
	if mv.Din == mv.To {
		return transferMove{}, false
	}
	for _, b := range out {
		if b.SectionID != mv.Din {
			return transferMove{}, false
		}
	}
	for _, b := range in {
		if b.SectionID != mv.To {
			return transferMove{}, false
		}
	}
	for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
		o, oOK := rowOfSex(out, sex)
		i, iOK := rowOfSex(in, sex)
		if !oOK || !iOK {
			return transferMove{}, false
		}
		if o == nil && i == nil {
			continue
		}
		if o == nil || i == nil || i.Qty != -o.Qty {
			return transferMove{}, false
		}
		n := int(-o.Qty)
		if sex == dbq.SexF {
			mv.F = &n
		} else {
			mv.M = &n
		}
	}
	if mv.F == nil && mv.M == nil {
		return transferMove{}, false
	}
	return mv, true
}

// rowOfSex is the one row of sex in rows: nil for none, ok false for more than
// one (a transfer has at most one row per sex and side).
func rowOfSex(rows []SnapshotBird, sex dbq.Sex) (row *SnapshotBird, ok bool) {
	for i := range rows {
		if rows[i].Sex != sex {
			continue
		}
		if row != nil {
			return nil, false
		}
		row = &rows[i]
	}
	return row, true
}

// farmName is the name of farm id of the entry: the entry's own farm is named
// by Info, a transfer's peer by the figures.
func (c rowsText) farmName(id uuid.UUID) string {
	if id == c.Entry.FarmID {
		return c.Info.FarmName
	}
	return c.Figures.farmNames[id]
}

// transferPeer is the entry's peer (În) farm: the farm itself for a transfer
// within one farm.
func transferPeer(e LockedEntry) uuid.UUID {
	if e.PeerFarmID != nil {
		return *e.PeerFarmID
	}
	return e.FarmID
}

// sameTransferFarm reports whether both sections of the transfer are in one farm.
func sameTransferFarm(c rowsText) bool {
	return transferPeer(c.Entry) == c.Entry.FarmID
}

// transferLabels are the two sides of a transfer's Toast and Dialog, as the
// create names them: Din always with its farm ("Hîrbovăț H7.2"), În with its
// farm only between farms ("H7.1" within a farm, "Telița H2" across farms).
func transferLabels(c rowsText, mv transferMove) (from, to string) {
	from = c.farmName(c.Entry.FarmID) + " " + mv.DinCode
	to = mv.ToCode
	if !sameTransferFarm(c) {
		to = c.farmName(transferPeer(c.Entry)) + " " + mv.ToCode
	}
	return from, to
}

// countOf0 is the count, 0 for a sex without a row.
func countOf0(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// numOfCount is the count as a num, nil for a sex without a row.
func numOfCount(n *int) *num.Num {
	if n == nil {
		return nil
	}
	return intNum(int64(*n))
}
