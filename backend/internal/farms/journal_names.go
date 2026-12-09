package farms

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// journalRow turns one JournalPage row into its wire row for p on today:
// the name (messages.Journal*, Q10), the figures, the sections and the
// actions.
func journalRow(ctx context.Context, db dbq.DBTX, p auth.Principal, r dbq.JournalPageRow, today timex.Day) (JournalRow, error) {
	row := JournalRow{Date: r.Date, Sections: []string{}}
	if r.PlacementDate != nil && r.AgeAtPlacementDays != nil {
		sapt := calc.SAPT(calc.SeriesAge{PlacementDate: *r.PlacementDate, AgeAtPlacementDays: int(*r.AgeAtPlacementDays)}, r.Date)
		row.SAPT = &sapt
	}
	if r.Mark != nil {
		id := r.ID
		row.CycleID, row.Kind, row.CycleMark = &id, JournalKindCycle, *r.Mark
		series := ""
		if r.MarkSeries != nil {
			series = *r.MarkSeries
		}
		row.Summary = messages.JournalCycleStart(series)
		if *r.Mark == CycleMarkEnd {
			row.Summary = messages.JournalCycleEnd(series)
		}
		return row, nil
	}

	id := r.ID
	kind := *r.EntryKind
	row.EntryID, row.Kind, row.Author = &id, string(kind), r.Author
	if r.EntrySource != nil {
		row.Source = *r.EntrySource
	}
	if r.CreatedBy != nil && row.Source != dbq.RecordSourceMigration && r.CreatedAt != nil {
		at := timex.At(*r.CreatedAt)
		row.At = &at
	}
	if r.Corrected && r.CorrectedAt != nil {
		by := ""
		if r.CorrectedBy != nil {
			by = *r.CorrectedBy
		}
		row.Corrected = &JournalCorrected{By: by, At: timex.At(*r.CorrectedAt)}
	}
	row.Summary = journalName(kind, r)
	row.Figures = journalFigures(kind, r)
	row.Sections = journalSections(r)

	meta := entries.EntryMeta{FarmIDs: journalEntryFarms(r), CreatedBy: r.CreatedBy, SeriesClosed: r.SeriesClosed}
	if r.CreatedAt != nil {
		meta.CreatedAt = *r.CreatedAt
	}
	a := entries.Actions(p, meta, today)
	act := JournalActions{Edit: a.Editable, Correct: a.Correctable, Delete: a.Editable || a.Correctable}
	// An entry the routes do not serve gets no actions (M9-D2). Only the kinds
	// that can be unserved are checked; migration and placement resolve
	// without a query (not in the kinds table).
	if (act.Edit || act.Correct || act.Delete) && needsServedCheck(kind) {
		ok, err := entries.EntryServable(ctx, db, id, kind)
		if err != nil {
			return JournalRow{}, fmt.Errorf("farms: journal servable %s: %w", id, err)
		}
		if !ok {
			act = JournalActions{}
		}
	}
	row.Actions = &act
	return row, nil
}

// needsServedCheck reports whether entries of kind may be unserved by the
// entry routes: a transfer (several section pairs), the per-farm migration
// entry, a placement.
func needsServedCheck(kind dbq.EntryKind) bool {
	switch kind {
	case dbq.EntryKindTransfer, dbq.EntryKindMigration, dbq.EntryKindPlacement:
		return true
	}
	return false
}

// journalName is an entry's Jurnal name (Q10). A Zilnic save with a
// mortality value counts its bird sections, as its audit summary does
// (D178: Istoric names a save as the Jurnal does).
func journalName(kind dbq.EntryKind, r dbq.JournalPageRow) string {
	switch kind {
	case dbq.EntryKindDaily:
		mortality := 0
		if len(r.MortCodes) > 0 {
			mortality = len(r.BirdCodes)
		}
		var eggs *messages.DailyEggs
		if len(r.EggCodes) > 0 {
			eggs = &messages.DailyEggs{Halls: r.EggCodes, Eggs: int(r.Eggs)}
		}
		return messages.JournalDaily(mortality, r.CullCodes, r.SexingCodes, eggs)
	case dbq.EntryKindFeedDaily:
		return messages.FeedDailySummary(int(r.FeedRows), int(r.FeedOf), r.FeedKg)
	case dbq.EntryKindSale:
		return messages.JournalSale(r.BirdCodes)
	case dbq.EntryKindTransfer:
		if r.EntryFarmID != nil && r.PeerFarmID != nil && *r.EntryFarmID == *r.PeerFarmID {
			return messages.JournalTransfer(r.OutCodes, r.InCodes)
		}
		from, to := "", ""
		if r.FromFarm != nil {
			from = *r.FromFarm
		}
		if r.ToFarm != nil {
			to = *r.ToFarm
		}
		return messages.JournalTransferFarms(from, to, len(r.BirdCodes))
	case dbq.EntryKindPlacement:
		return messages.JournalPlacement(len(r.BirdCodes))
	case dbq.EntryKindWeighing:
		return messages.JournalWeighing(r.WeightCodes)
	case dbq.EntryKindDelivery:
		return messages.DeliverySummary(r.DeliveryKg, r.DeliveryType)
	}
	return ""
}

// journalFigures are an entry's figures on this farm (Q10). A delivery
// carries its kg and nothing else: no price, for any role.
func journalFigures(kind dbq.EntryKind, r dbq.JournalPageRow) JournalFigures {
	var f JournalFigures
	if r.HasF {
		v := int(r.BirdF)
		f.F = &v
	}
	if r.HasM {
		v := int(r.BirdM)
		f.M = &v
	}
	if len(r.EggCodes) > 0 {
		v := int(r.Eggs)
		f.Eggs = &v
	}
	switch {
	case kind == dbq.EntryKindFeedDaily && r.FeedRows > 0:
		kg := num.Of(r.FeedKg)
		f.Kg = &kg
	case kind == dbq.EntryKindDelivery && r.Deliveries > 0:
		kg := num.Of(r.DeliveryKg)
		f.Kg = &kg
	}
	if r.WeightNF > 0 || r.WeightNM > 0 {
		f.Weight = &JournalWeight{}
		if r.WeightNF > 0 {
			w := num.Of(r.WeightF)
			f.Weight.F = &w
		}
		if r.WeightNM > 0 {
			w := num.Of(r.WeightM)
			f.Weight.M = &w
		}
	}
	return f
}

// journalSections are the farm's sections the save names: bird, feed and
// weighing sections (each in tree order), then the egg units, once each.
func journalSections(r dbq.JournalPageRow) []string {
	out := []string{}
	for _, codes := range [][]string{r.BirdCodes, r.FeedCodes, r.WeightCodes, r.EggCodes} {
		for _, c := range codes {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// journalEntryFarms are the entry's farm and, for a transfer, its peer farm:
// the caller needs every one to change it (§3.1).
func journalEntryFarms(r dbq.JournalPageRow) []uuid.UUID {
	var out []uuid.UUID
	if r.EntryFarmID != nil {
		out = append(out, *r.EntryFarmID)
	}
	if r.PeerFarmID != nil && (r.EntryFarmID == nil || *r.PeerFarmID != *r.EntryFarmID) {
		out = append(out, *r.PeerFarmID)
	}
	return out
}
