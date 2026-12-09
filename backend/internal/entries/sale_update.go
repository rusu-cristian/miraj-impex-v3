package entries

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Vânzare adapter of PUT /api/entries/{id} and of the undo of its update
// (§7.8, §6.1, §6.15; plan M7-D8, Q8): the count per section × sex and the buyer
// and the note change; the farm and the date are fixed (400 on values). A count
// that changes is written in place, one that goes to 0 or a dropped row
// soft-deletes, a new one inserts (SaleInsertBirdEvents). §6.1 runs on the pairs
// whose count goes down: a raised sale (the Corectează removal form). A lowered
// sale gives birds back and reopens its cycle through Reconcile.

// SaleUpdateRequest is a PUT of a Vânzare entry (EntryUpdateRequest, the create's values).
type SaleUpdateRequest = EntryUpdateRequest[SaleValues]

// updateSale decodes and checks a Vânzare PUT (level 1: the body as
// SaleUpdateRequest, the role and the farm of the stored entry, the farm's
// sections read for SaleRefs, validateSaleUpdate) and runs it.
func (h *Handler) updateSale(w http.ResponseWriter, r *http.Request, p auth.Principal, t updateTarget) (Result, error) {
	req, err := httpx.Decode[SaleUpdateRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		return Result{}, err
	}
	if err := checkMover(p, t.FarmID); err != nil { // manager and owner only, the farm checked by the entry read
		return Result{}, err
	}
	refs, err := h.svc.SaleRefs(r.Context(), t.FarmID)
	if err != nil {
		return Result{}, err
	}
	var v httpx.Validator
	validateSaleUpdate(&v, req, t, refs)
	if err := v.Err(); err != nil {
		return Result{}, err
	}
	return h.svc.UpdateSale(r.Context(), p, t.ID, req)
}

// validateSaleUpdate is the level-1 check of a Vânzare PUT (§7.0b): validateHead
// (ifVersion; values.farmId and values.date equal to the stored ones), the values
// as a Vânzare create checks them (the leaf sections of the farm, the counts
// integral ≥ 0 with a count above 0, the buyer and the note) with every path
// under "values.", validateTail.
func validateSaleUpdate(v *httpx.Validator, r SaleUpdateRequest, t updateTarget, refs SaleRefs) {
	r.validateHead(v, t, r.Values.FarmID, r.Values.Date)
	var values httpx.Validator
	SaleCreateRequest{SaleValues: r.Values}.Validate(&values, refs)
	addIssuesUnder(v, "values.", values)
	r.validateTail(v)
}

// UpdateSale edits or corrects Vânzare entry id for p on the change runner
// (M7-D8); req must have passed validateSaleUpdate. The author on the creation
// day edits (no Motiv, the create's Toast); a manager on own farms or the owner
// corrects (Motiv required, "Corecție salvată · …"). Under the locks
// (planSaleUpdate). A dry run answers 200 CorrectionPreview and rolls back.
func (s *Service) UpdateSale(ctx context.Context, p auth.Principal, id uuid.UUID, req SaleUpdateRequest) (Result, error) {
	if err := checkMover(p); err != nil {
		return Result{}, err
	}
	return s.runner.Change(ctx, p, ChangeSpec{
		EntryID: id, Action: dbq.AuditActionUpdate, DryRun: req.DryRun, Meta: req.meta(), Allow: allowUpdate(p),
	}, func(ctx context.Context, tx *ChangeTx) (Saved, error) {
		return planSaleUpdate(ctx, tx, req)
	})
}

// planSaleUpdate is the Vânzare adapter's plan of a PUT (UpdateSale), in this
// order under the locks: the head (values.farmId and values.date equal the
// stored ones, ifVersion); the diff of the counts, the buyer and the note (none
// → 422 "Nu ai schimbat nicio cifră."); the Motiv of a correction; the bird rows
// (planRows, the new pairs inserted by SaleInsertBirdEvents); the buyer and the
// note; UpdateHeader; §6.1 on the pairs that go down (saleRefusals); Tx.Reconcile
// of the farm (M7-D3). A raised sale that empties the farm needs no confirm here
// (Q6 is for creates). Any refusal answers 422 REFUSED, or the dry run's preview.
func planSaleUpdate(ctx context.Context, tx *ChangeTx, req SaleUpdateRequest) (Saved, error) {
	e := tx.Entry
	v := req.Values
	if e.Kind != dbq.EntryKindSale {
		return Saved{}, httpx.NotFound()
	}
	if err := checkUpdateHead(tx, v.FarmID, v.Date, req.IfVersion); err != nil {
		return Saved{}, err
	}
	stored, err := tx.Stored(ctx)
	if err != nil {
		return Saved{}, err
	}
	secs, err := tx.Q.SaleSections(ctx, e.FarmID)
	if err != nil {
		return Saved{}, fmt.Errorf("entries: sale sections: %w", err)
	}
	codes := make(map[uuid.UUID]string, len(secs))
	for _, s := range secs {
		if s.SectionID != nil && s.Code != nil {
			codes[*s.SectionID] = *s.Code
		}
	}
	next := StoredEntry{Kind: e.Kind, FarmID: e.FarmID, Date: e.Date, Rows: saleSnapshot(v, codes), Buyer: v.buyer(), Note: v.note()}
	diffs := saleDiff(stored, next)

	correction := !tx.Actions.Editable
	action := messages.ActionSave
	if correction {
		action = messages.ActionCorrection
	}
	preview := func(p CorrectionPreview) (Saved, error) {
		p.Changes = fieldChanges(diffs)
		return Saved{}, tx.Preview(newCorrectionPreview(p))
	}
	if len(diffs) == 0 { // §6.15
		msg := messages.NothingChanged()
		refusals := []httpx.Refusal{{Field: "values", Message: msg}}
		if tx.DryRun {
			return preview(CorrectionPreview{Refusals: refusals})
		}
		return Saved{}, httpx.Refused(msg, refusals, []httpx.Warning{})
	}
	reason := req.reason()
	if correction && reason == "" && !tx.DryRun { // §6.15: the sentence names the change
		return Saved{}, httpx.Validation(httpx.Issue{Path: "reason", Code: httpx.IssueRequired, Message: fieldsReasonMissing(diffs)})
	}

	f := rowFigures{birds: moveOf(stored.Rows.BirdEvents, next.Rows.BirdEvents)}
	if err := readAlive(ctx, tx, &f, len(f.birds.pairs) > 0); err != nil {
		return Saved{}, err
	}
	w := planRows(stored.Rows, next.Rows)
	inserts := w.insertBirds // a sex × section pair the sale did not have: a sale row, not a daily one
	w.insertBirds = nil
	if err := w.apply(ctx, tx); err != nil {
		return Saved{}, err
	}
	if len(inserts) > 0 {
		rows := make([]saleBirdRow, len(inserts))
		for i, b := range inserts {
			rows[i] = saleBirdRow{SectionID: b.SectionID, Sex: b.Sex, Qty: b.Qty}
		}
		js, err := jsonRows(rows)
		if err != nil {
			return Saved{}, err
		}
		if err := tx.Q.SaleInsertBirdEvents(ctx, dbq.SaleInsertBirdEventsParams{EntryID: e.ID, FarmID: e.FarmID, Date: e.Date, Rows: js}); err != nil {
			return Saved{}, err
		}
	}
	if err := writeFreeText(ctx, tx, stored, next.Buyer, next.Note); err != nil {
		return Saved{}, err
	}
	ref, err := tx.UpdateHeader(ctx, e.VersionAt, e.Corrected || correction)
	if err != nil {
		return Saved{}, err
	}

	var refusals []httpx.Refusal
	banner := ""
	if down := f.birds.down(); len(down) > 0 { // §6.1 from the entry date (M7-D4): a raised sale
		bad, err := tx.CheckCounts(ctx, down, e.Date)
		if err != nil {
			return Saved{}, err
		}
		refusals, banner = saleRefusals(bad, saleCounts(next.Rows.BirdEvents), salePaths(v), action, tx.Today)
	}
	changes, cycleRefusals, err := tx.Reconcile(ctx, e.FarmIDs(), e.Date, action) // M7-D3
	if err != nil {
		return Saved{}, err
	}
	if len(cycleRefusals) > 0 && banner == "" {
		banner = cycleRefusals[0].Message
	}
	refusals = append(refusals, cycleRefusals...)

	if tx.DryRun {
		return preview(CorrectionPreview{
			Effects: cycleLines(changes), Alive: f.previewAlive(e.Date, tx.Today), CheckedDays: f.checkedDays(e.Date, tx.Today),
			Refusals: refusals, Warnings: []httpx.Warning{},
		})
	}
	if len(refusals) > 0 {
		return Saved{}, httpx.Refused(banner, refusals, []httpx.Warning{})
	}

	sections := rowSections(next.Rows.BirdEvents)
	summary := messages.JournalSale(sections)
	toast := saleCorrectedToast(diffs, f)
	if !correction { // an author edit: the create's Toast (Q15)
		from, err := tx.Q.LedgerFarmName(ctx, e.FarmID)
		if err != nil {
			return Saved{}, err
		}
		soldF, soldM := saleTotals(next.Rows.BirdEvents)
		closed := false
		for _, c := range changes {
			closed = closed || c.Kind == ledger.CycleClose
		}
		toast = messages.SaleSaved(soldF, soldM, from, closed)
	}
	at := timex.At(tx.Now)
	var motiv *string
	if correction {
		motiv = &reason
	}
	events := []live.Event{live.EntryUpdated(live.EntryPayload{
		EntryID: e.ID, Kind: e.Kind, FarmIDs: e.FarmIDs(), Dates: []timex.Day{e.Date}, Sections: fieldSections(diffs),
		RecordTypes: []string{recordTypeSale}, Author: &tx.Principal.Name, At: at, Summary: summary, Corrected: e.Corrected || correction,
	})}
	resp := EntryWriteResponse{Entry: ref, Warnings: []httpx.Warning{}, Toast: toast, AsOf: at}
	if len(f.birds.pairs) > 0 {
		_, alive, _ := f.farmMoved(e.FarmID)
		resp.Alive = &alive
	}
	return Saved{
		Response: resp,
		Audit: audit.Row{
			Reason: motiv, SameDayAuthor: !correction, RecordTypes: []string{recordTypeSale}, Summary: &summary,
			Changes:   fieldChanges(diffs),
			OldValues: updateSnapshot{Snapshot: stored.Rows, Corrected: e.Corrected, Buyer: stored.Buyer, Note: stored.Note},
			NewValues: saleAuditValues{FarmID: e.FarmID, Date: e.Date, Buyer: next.Buyer, Note: next.Note, Rows: saleAuditRows(v, codes)},
		},
		Events: append(events, f.countsEvent(e)...),
	}, nil
}

// saleDiff is the diff of two Vânzare states old → new (the update's, the
// undo's): the counts per section × sex that differ, "H6.1 ♀ vânzare 676 → 670"
// (AuditKeySale), then the buyer and the note as text when they differ.
func saleDiff(old, new StoredEntry) []fieldDiff {
	oldN, newN := saleCounts(old.Rows.BirdEvents), saleCounts(new.Rows.BirdEvents)
	var out []fieldDiff
	seen := map[ledger.SectionSex]bool{}
	visit := func(rows []SnapshotBird) {
		for _, b := range rows {
			k := ledger.SectionSex{SectionID: b.SectionID, Sex: b.Sex}
			if seen[k] || oldN[k] == newN[k] {
				seen[k] = true
				continue
			}
			seen[k] = true
			out = append(out, fieldDiff{SectionID: b.SectionID, Label: messages.SaleLabel(b.Section, b.Sex), Change: audit.Change{
				Key: messages.AuditKeySale(b.Section, b.Sex), Section: b.Section, Sex: b.Sex, Field: string(b.Sex),
				Old: audit.Int(int64(oldN[k])), New: audit.Int(int64(newN[k])),
			}})
		}
	}
	visit(new.Rows.BirdEvents)
	visit(old.Rows.BirdEvents)
	if !sameString(old.Buyer, new.Buyer) {
		out = append(out, fieldDiff{Label: messages.BuyerLabel(), Change: audit.Change{
			Key: messages.AuditKeyBuyer(), Field: "buyer", Old: audit.OptText(old.Buyer), New: audit.OptText(new.Buyer),
		}})
	}
	if !sameString(old.Note, new.Note) {
		out = append(out, fieldDiff{Label: messages.NoteLabel(), Change: audit.Change{
			Key: messages.AuditKeyNote(), Field: "note", Old: audit.OptText(old.Note), New: audit.OptText(new.Note),
		}})
	}
	return out
}

// saleCounts are a sale's birds sold per section × sex (the positive counts of
// its negative rows).
func saleCounts(rows []SnapshotBird) map[ledger.SectionSex]int {
	out := map[ledger.SectionSex]int{}
	for _, b := range rows {
		out[ledger.SectionSex{SectionID: b.SectionID, Sex: b.Sex}] += int(-b.Qty)
	}
	return out
}

// saleTotals are the birds a sale sells in ♀ and ♂.
func saleTotals(rows []SnapshotBird) (f, m int) {
	for _, b := range rows {
		if b.Sex == dbq.SexM {
			m += int(-b.Qty)
		} else {
			f += int(-b.Qty)
		}
	}
	return f, m
}

// saleSnapshot is the rows a Vânzare's values write (a sex with a count above 0;
// the sections' codes from codes), as Snapshot rows without ids.
func saleSnapshot(v SaleValues, codes map[uuid.UUID]string) Snapshot {
	var out Snapshot
	for _, row := range v.Rows {
		for _, c := range []struct {
			sex dbq.Sex
			n   *num.Num
		}{{dbq.SexF, row.F}, {dbq.SexM, row.M}} {
			if n := saleCountOf(c.n); n > 0 {
				out.BirdEvents = append(out.BirdEvents, SnapshotBird{
					SectionID: row.SectionID, Section: codes[row.SectionID], Sex: c.sex, Type: dbq.BirdEventTypeSale, Qty: int32(-n),
				})
			}
		}
	}
	return out
}

// saleAuditRows are the sections a Vânzare's values write, with their counts
// (the create's audit shape, saleAuditRow).
func saleAuditRows(v SaleValues, codes map[uuid.UUID]string) []saleAuditRow {
	out := []saleAuditRow{}
	for _, row := range v.Rows {
		ar := saleAuditRow{SectionID: row.SectionID, Section: codes[row.SectionID]}
		wrote := false
		if n := saleCountOf(row.F); n > 0 {
			ar.F, wrote = &n, true
		}
		if n := saleCountOf(row.M); n > 0 {
			ar.M, wrote = &n, true
		}
		if wrote {
			out = append(out, ar)
		}
	}
	return out
}

// saleCountOf is a sale's count as typed (Validate: integral, within int32), 0 for none.
func saleCountOf(n *num.Num) int {
	if n == nil {
		return 0
	}
	return int(n.Decimal().IntPart())
}

// salePaths are the request paths of the counts a sale sends, per section × sex
// ("values.rows[1].M").
func salePaths(v SaleValues) map[ledger.SectionSex]string {
	out := map[ledger.SectionSex]string{}
	for i, row := range v.Rows {
		for _, c := range []struct {
			sex dbq.Sex
			n   *num.Num
		}{{dbq.SexF, row.F}, {dbq.SexM, row.M}} {
			if saleCountOf(c.n) > 0 {
				out[ledger.SectionSex{SectionID: row.SectionID, Sex: c.sex}] = "values.rows[" + strconv.Itoa(i) + "]." + string(c.sex)
			}
		}
	}
	return out
}

// saleRefusals is §6.1 on the pairs a raised sale took below 0 (M7-D4, M7-D8):
// the Corectează removal form on the sale's count of the pair, "H6.2 ♂ 95: ar
// lăsa −2 cocoși azi, 18.11.2026. Scrie cel mult 93." with Max 93 (the most that
// may be sold), and the §6.1 banner of the first pair.
func saleRefusals(bad []ledger.Negative, typed map[ledger.SectionSex]int, paths map[ledger.SectionSex]string,
	action messages.CountAction, today timex.Day) ([]httpx.Refusal, string) {
	var out []httpx.Refusal
	banner := ""
	for _, n := range bad {
		k := ledger.SectionSex{SectionID: n.SectionID, Sex: n.Sex}
		sold := typed[k]
		most := sold + n.MinAliveEnd // no count of this sale keeps the pair ≥ 0 beyond it
		if most < 0 {
			most = 0
		}
		field, ok := paths[k]
		if !ok { // a pair whose sale row is gone: the sale's rows as a whole
			field = "values.rows"
		}
		first, last, low := n.FirstDate, n.LastDate, n.MinAliveEnd
		out = append(out, httpx.Refusal{
			Field: field, SectionCode: n.Code, Sex: string(n.Sex), Max: &most,
			FirstNegativeDate: &first, LastNegativeDate: &last, MinAliveEnd: &low,
			Message: messages.RemovalBound(n.Code, n.Sex, sold, n.LastDate, n.MinAliveEnd, today, most),
		})
		if banner == "" {
			banner = messages.NegativeBanner(action, n.Code, n.Sex, n.FirstDate, n.FirstAliveEnd, n.TodayAliveEnd, today)
		}
	}
	return out, banner
}

// saleCorrectedToast is a Vânzare correction's Toast (Q15, as correctionToast):
// one count "Corecție salvată · H6.1 ♀ vânzare 676 → 670 · în viață ♀ 3 548" (the
// section's birds of that sex at the end of today), one other value "Corecție
// salvată · cumpărător …"; several values "Corecție salvată · 3 valori · în
// viață azi ♀ … · ♂ …" when birds moved, else "Corecție salvată · 3 valori".
func saleCorrectedToast(diffs []fieldDiff, f rowFigures) string {
	if len(diffs) == 1 {
		d := diffs[0]
		from, to := d.shown(d.Change.Old), d.shown(d.Change.New)
		if d.SectionID != uuid.Nil {
			return messages.CorrectionSavedAlive(d.Label, from, to, d.Change.Sex, countOf(f.sectionAfter(d.SectionID), d.Change.Sex))
		}
		return messages.CorrectionSaved(d.Label, from, to)
	}
	if after := f.farmAfter(); after != nil {
		return messages.CorrectionsSavedAlive(len(diffs), after.F, after.M)
	}
	return messages.CorrectionsSaved(len(diffs))
}

// saleRowsOK reports whether rows are a sale's rows: at least one live sale row,
// each a negative count (the undo of an update checks its old_values, else 409).
func saleRowsOK(rows []SnapshotBird) bool {
	if len(rows) == 0 {
		return false
	}
	for _, b := range rows {
		if b.Type != dbq.BirdEventTypeSale || b.Qty >= 0 {
			return false
		}
	}
	return true
}

// writeFreeText writes a sale's buyer and note when they differ from now's: the
// update's write, and the undo's restore of the values before it. Other kinds
// have no free text and write nothing.
func writeFreeText(ctx context.Context, tx *ChangeTx, now StoredEntry, buyer, note *string) error {
	if now.Kind != dbq.EntryKindSale || (sameString(now.Buyer, buyer) && sameString(now.Note, note)) {
		return nil
	}
	if err := tx.Q.SaleUpdateBuyerNote(ctx, dbq.SaleUpdateBuyerNoteParams{Buyer: buyer, Note: note, ID: tx.Entry.ID}); err != nil {
		return fmt.Errorf("entries: sale buyer and note: %w", err)
	}
	return nil
}
