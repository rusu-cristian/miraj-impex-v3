package entries

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// weighingKind is the Cântărire kind's adapter (kindAdapter, ARC-1, M9-D5):
// one weighing row of a section × sex. Its PUT and the undo of its update are
// weighing_update.go.
type weighingKind struct{}

// load reads the live weighing row of the entry and names its section.
func (weighingKind) load(ctx context.Context, q *dbq.Queries, s *StoredEntry) error {
	rows, err := q.EntryWeighingRows(ctx, s.ID)
	if err != nil {
		return fmt.Errorf("entries: weighing rows of %s: %w", s.ID, err)
	}
	for _, r := range rows {
		s.Rows.Weighings = append(s.Rows.Weighings, SnapshotWeighing{
			ID: r.ID, SectionID: r.SectionID, Section: r.SectionCode, Sex: r.Sex, AvgWeightG: num.Of(r.AvgWeightG),
			CvPct: nullNum(r.CvPct), UniformityPct: nullNum(r.UniformityPct), SampleSize: r.SampleSize,
		})
		s.addSection(EntrySection{ID: r.SectionID, Code: r.SectionCode, HallCode: r.HallCode})
	}
	return nil
}

func (weighingKind) values(s StoredEntry) any { return s.Weighing() }

func (weighingKind) update(h *Handler, w http.ResponseWriter, r *http.Request, p auth.Principal, t updateTarget) (Result, error) {
	return h.updateWeighing(w, r, p, t)
}

func (weighingKind) undoUpdate(ctx context.Context, tx *ChangeTx, before updateSnapshot) (Saved, error) {
	return planUndoWeighingUpdate(ctx, tx, before)
}

// createUndoStale: a weighing's audit rows name every change of it.
func (weighingKind) createUndoStale(Snapshot) bool { return false }

// section: a weighing is deleted whole.
func (weighingKind) section(StoredEntry, uuid.UUID) (Snapshot, error) {
	return Snapshot{}, badSection()
}

func (weighingKind) removalEffect(c rowsText) string {
	w := c.Rows.Weighings[0]
	var by *string
	var on *timex.Day
	if cb := correctedBy(c.Entry, c.Info); cb != nil {
		by, on = &cb.By, &cb.On
	}
	return messages.WeighingDeleteEffect(authorOf(c.Info), c.Entry.CreatedAt, by, on, w.Section, w.Sex, w.AvgWeightG.Decimal())
}

func (weighingKind) removalToast(c rowsText) string {
	w := c.Rows.Weighings[0]
	if c.Undo {
		return messages.WeighingUndone(w.Section, w.Sex)
	}
	return messages.WeighingDeleted(c.Entry.Date, w.Section, w.Sex)
}

func (weighingKind) restoreToast(c rowsText) string {
	w := c.Rows.Weighings[0]
	return messages.WeighingRestored(w.Section, w.Sex, w.AvgWeightG.Decimal())
}

// summary: "Cântărire · H5.1".
func (weighingKind) summary(c rowsText) string {
	return messages.JournalWeighing([]string{c.Rows.Weighings[0].Section})
}

// holderMessage: the weighing_uq key (section, day, sex) is held by another
// live weighing: the Cântărire sentence naming its time.
func (weighingKind) holderMessage(h dbq.EntryRestoreHolderRow, day timex.Day) string {
	return messages.WeighingAlreadyEntered(h.Code, h.Sex, day, h.CreatedAt)
}

// Weighing is a weighing entry's row as WeighingValues (zero values when its
// row is gone).
func (s StoredEntry) Weighing() WeighingValues {
	v := WeighingValues{FarmID: s.FarmID, Date: s.Date}
	if len(s.Rows.Weighings) > 0 {
		w := s.Rows.Weighings[0]
		avg := w.AvgWeightG
		v.SectionID, v.Sex, v.AvgWeightG, v.CvPct, v.UniformityPct, v.SampleSize = w.SectionID, w.Sex, &avg, w.CvPct, w.UniformityPct, int32Num(w.SampleSize)
	}
	return v
}
