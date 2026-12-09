package entries

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// saleKind is the Vânzare kind's adapter (kindAdapter, ARC-1, M7-D6): one
// negative bird_event row per section and sex with a count, plus the buyer and
// the note on the entry. Its PUT is sale_update.go, its undo of an update
// move_undo.go.
type saleKind struct{}

// load reads the live sale rows (tree order) and the entry's buyer and note.
func (saleKind) load(ctx context.Context, q *dbq.Queries, s *StoredEntry) error {
	rows, err := q.EntryBirdRows(ctx, s.ID)
	if err != nil {
		return fmt.Errorf("entries: bird rows of %s: %w", s.ID, err)
	}
	for _, b := range rows {
		s.Rows.BirdEvents = append(s.Rows.BirdEvents, SnapshotBird{
			ID: b.ID, SectionID: b.SectionID, Section: b.Code, Sex: b.Sex, Type: b.Type, Qty: b.Qty,
			CullReason: b.CullReason,
		})
		s.addSection(EntrySection{ID: b.SectionID, Code: b.Code, HallCode: b.HallCode, Retired: b.Retired})
	}
	bn, err := q.EntryBuyerNote(ctx, s.ID)
	if err != nil {
		return fmt.Errorf("entries: buyer and note of %s: %w", s.ID, err)
	}
	s.Buyer, s.Note = bn.Buyer, bn.Note
	return nil
}

func (saleKind) values(s StoredEntry) any { return s.Sale() }

// update is the PUT of a sale (T10); until then it answers 404.
func (saleKind) update(h *Handler, w http.ResponseWriter, r *http.Request, p auth.Principal, t updateTarget) (Result, error) {
	return h.updateSale(w, r, p, t)
}

// undoUpdate is the undo of a sale's PUT (planUndoMove): the update's old_values
// must be a sale's rows, else 409 STALE.
func (saleKind) undoUpdate(ctx context.Context, tx *ChangeTx, before updateSnapshot) (Saved, error) {
	if !saleRowsOK(before.BirdEvents) {
		return Saved{}, httpx.Stale()
	}
	codes := rowSections(before.BirdEvents)
	text := undoText{Summary: messages.JournalSale(codes), Record: recordTypeSale, Sections: codes}
	return planUndoMove(ctx, tx, before, text, saleDiff, fieldsUndone)
}

// createUndoStale: every change of a sale is audited on its entry.
func (saleKind) createUndoStale(Snapshot) bool { return false }

// section: a sale is deleted whole.
func (saleKind) section(StoredEntry, uuid.UUID) (Snapshot, error) {
	return Snapshot{}, badSection()
}

// removalEffect is the Vânzare Dialog sentence (§6.15, M7-D6): the signed counts
// the sale takes, its sections, and the farm's birds at the end of today before
// → after.
func (saleKind) removalEffect(c rowsText) string {
	f := c.Figures
	var aliveF, aliveM *messages.AliveMove
	if after := f.farmAfter(); after != nil {
		aliveF, aliveM = aliveMove(f.farm.F, after.F), aliveMove(f.farm.M, after.M)
	}
	return messages.SaleDeleteEffect(c.Info.Author, c.Entry.CreatedAt, f.birds.qty.F, f.birds.qty.M, f.birds.sections,
		c.Info.FarmName, aliveF, aliveM)
}

func (saleKind) removalToast(c rowsText) string {
	if c.Undo {
		return messages.SaleUndone(c.Entry.Date)
	}
	q := c.Figures.birds.qty
	return messages.SaleDeleted(c.Entry.Date, -q.F, -q.M, c.Info.FarmName)
}

func (saleKind) restoreToast(c rowsText) string {
	q := c.Figures.birds.qty
	return messages.SaleRestored(c.Entry.Date, -q.F, -q.M, c.Info.FarmName)
}

// summary: "Vânzare · H6.1, H6.2" (the create's Jurnal name).
func (saleKind) summary(c rowsText) string {
	return messages.JournalSale(c.Figures.birds.sections)
}

// holderMessage: a sale row has no unique key; the generic sentence.
func (saleKind) holderMessage(dbq.EntryRestoreHolderRow, timex.Day) string {
	return messages.EntryAlreadySaved()
}

// Sale is a sale entry's rows as SaleValues: one row per section in tree order,
// the counts sold per sex (a sex without a row left nil), the buyer and the note.
func (s StoredEntry) Sale() SaleValues {
	v := SaleValues{FarmID: s.FarmID, Date: s.Date, Buyer: s.Buyer, Note: s.Note, Rows: []SaleRow{}}
	for _, b := range s.Rows.BirdEvents {
		i := slices.IndexFunc(v.Rows, func(r SaleRow) bool { return r.SectionID == b.SectionID })
		if i < 0 {
			v.Rows = append(v.Rows, SaleRow{SectionID: b.SectionID})
			i = len(v.Rows) - 1
		}
		if b.Sex == dbq.SexM {
			v.Rows[i].M = intNum(-int64(b.Qty))
		} else {
			v.Rows[i].F = intNum(-int64(b.Qty))
		}
	}
	return v
}
