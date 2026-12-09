package entries

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Transfer adapter of PUT /api/entries/{id} (§7.8, §6.1, §6.15; plan M7-D8,
// Q8, Q9): only the two counts F and M change; the date, the Din section and
// the În section are fixed (D101). A count that changes is written in place on
// both of its rows, one that goes to 0 soft-deletes them, a new one inserts a
// pair. §6.1 runs on the pairs whose count goes down: Din when raised (the
// Corectează removal form), În when lowered (inflowRefusal, the sale form when a
// sale took the birds).

// recordTypeTransfer is the S17 chip and the audit record type of a transfer.
const recordTypeTransfer = "transfer"

// TransferUpdateRequest is a PUT of a Transfer entry (EntryUpdateRequest, the
// create shape of its values).
type TransferUpdateRequest = EntryUpdateRequest[TransferValues]

// updateTransfer decodes and checks a Transfer PUT (level 1: the body as
// TransferUpdateRequest with every member known, the role, the two stored
// sections read for TransferRefs, validateTransferUpdate) and runs it.
func (h *Handler) updateTransfer(w http.ResponseWriter, r *http.Request, p auth.Principal, t updateTarget) (Result, error) {
	req, err := httpx.Decode[TransferUpdateRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		return Result{}, err
	}
	if err := checkMover(p, t.FarmID); err != nil { // manager and owner only, the farm checked by the entry read
		return Result{}, err
	}
	refs, err := h.svc.TransferRefs(r.Context(), req.Values.FromSectionID, req.Values.ToSectionID)
	if err != nil {
		return Result{}, err
	}
	// the farms of the body's sections, before the validation echoes any code
	if err := checkMover(p, refs.farmsOf(req.Values.FromSectionID, req.Values.ToSectionID)...); err != nil {
		return Result{}, err
	}
	var v httpx.Validator
	validateTransferUpdate(&v, req, t, refs)
	if err := v.Err(); err != nil {
		return Result{}, err
	}
	return h.svc.UpdateTransfer(r.Context(), p, t.ID, req)
}

// validateTransferUpdate is the level-1 check of a Transfer PUT (§7.0b):
// validateHead (ifVersion; values.date equal to the stored one), the values as
// a Transfer create checks them (the sections, the counts integral ≥ 0 with a
// sum > 0) with every path under "values.", validateTail.
func validateTransferUpdate(v *httpx.Validator, r TransferUpdateRequest, t updateTarget, refs TransferRefs) {
	r.validateHead(v, t, uuid.Nil, r.Values.Date)
	var values httpx.Validator
	TransferCreateRequest{TransferValues: r.Values}.Validate(&values, refs)
	addIssuesUnder(v, "values.", values)
	r.validateTail(v)
}

// UpdateTransfer edits or corrects Transfer entry id for p on the change runner
// (M7-D8); req must have passed validateTransferUpdate. The author on the
// creation day edits (no Motiv, the create's Toast, Q15); a manager on own farms
// or the owner corrects (Motiv required, "Corecție salvată · …"). Under the locks
// (planTransferUpdate). A dry run answers 200 CorrectionPreview and rolls back.
func (s *Service) UpdateTransfer(ctx context.Context, p auth.Principal, id uuid.UUID, req TransferUpdateRequest) (Result, error) {
	if err := checkMover(p); err != nil {
		return Result{}, err
	}
	return s.runner.Change(ctx, p, ChangeSpec{
		EntryID: id, Action: dbq.AuditActionUpdate, DryRun: req.DryRun, Meta: req.meta(), Allow: allowUpdate(p),
	}, func(ctx context.Context, tx *ChangeTx) (Saved, error) {
		return planTransferUpdate(ctx, tx, req)
	})
}

// planTransferUpdate is the Transfer adapter's plan of a PUT (UpdateTransfer), in
// this order under the locks: the head (values.date and the sections equal the
// stored ones, ifVersion); the diff of F and M (none → 422 "Nu ai schimbat nicio
// cifră."); the Motiv of a correction; the rows (planTransferRows) with the
// bird figures read before them; UpdateHeader; §6.1 on the moved pairs that go
// down (transferRefusals); Tx.Reconcile of both farms (M7-D3). Any refusal
// answers 422 REFUSED, or the dry run's preview.
func planTransferUpdate(ctx context.Context, tx *ChangeTx, req TransferUpdateRequest) (Saved, error) {
	e := tx.Entry
	v := req.Values
	if e.Kind != dbq.EntryKindTransfer {
		return Saved{}, httpx.NotFound()
	}
	if err := checkUpdateHead(tx, e.FarmID, v.Date, req.IfVersion); err != nil {
		return Saved{}, err
	}
	stored, err := tx.Stored(ctx)
	if err != nil {
		return Saved{}, err
	}
	mv, _ := transferOf(stored.Rows.BirdEvents) // the live rows passed the shape check (Stored)
	var sections httpx.Validator
	sections.Check(v.FromSectionID == mv.Din, "values.fromSectionId", httpx.IssueOutOfRange, messages.InvalidData())
	sections.Check(v.ToSectionID == mv.To, "values.toSectionId", httpx.IssueOutOfRange, messages.InvalidData())
	if err := sections.Err(); err != nil {
		return Saved{}, err
	}

	correction := !tx.Actions.Editable
	action := messages.ActionSave
	if correction {
		action = messages.ActionCorrection
	}
	from, to, err := transferFarmNames(ctx, tx.Q, e)
	if err != nil {
		return Saved{}, err
	}
	cur := stored.Transfer()
	diffs := transferDiffs(mv.DinCode, mv.ToCode, cur, v)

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

	after, writes, inserts, err := planTransferRows(stored.Rows.BirdEvents, mv, cur, v, e, transferPeer(e))
	if err != nil {
		return Saved{}, err
	}
	f := rowFigures{birds: moveOf(stored.Rows.BirdEvents, after)}
	if err := readAlive(ctx, tx, &f, true); err != nil {
		return Saved{}, err
	}
	if err := writes.apply(ctx, tx); err != nil {
		return Saved{}, err
	}
	if len(inserts) > 0 {
		rows, err := jsonRows(inserts)
		if err != nil {
			return Saved{}, err
		}
		if err := tx.Q.TransferInsertBirdEvents(ctx, dbq.TransferInsertBirdEventsParams{EntryID: e.ID, Date: e.Date, Rows: rows}); err != nil {
			return Saved{}, err
		}
	}
	ref, err := tx.UpdateHeader(ctx, e.VersionAt, e.Corrected || correction)
	if err != nil {
		return Saved{}, err
	}

	var refusals []httpx.Refusal
	banner := ""
	if down := f.birds.down(); len(down) > 0 { // §6.1 from the entry date (M7-D4)
		bad, err := tx.CheckCounts(ctx, down, e.Date)
		if err != nil {
			return Saved{}, err
		}
		refusals, banner, err = transferRefusals(ctx, tx, bad, mv, v, action, to)
		if err != nil {
			return Saved{}, err
		}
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

	nF, nM := v.count(dbq.SexF), v.count(dbq.SexM)
	_, alive, _ := f.farmMoved(e.FarmID)
	summary := transferJournal(e, mv, from, to)
	toast := fieldsCorrected(diffs)
	if !correction { // an author edit: the create's Toast (Q15)
		toast = messages.TransferSaved(nF, nM, from+" "+mv.DinCode, transferToLabel(e, mv, to), "")
	}
	at := timex.At(tx.Now)
	var motiv *string
	if correction {
		motiv = &reason
	}
	events := []live.Event{live.EntryUpdated(live.EntryPayload{
		EntryID: e.ID, Kind: e.Kind, FarmIDs: e.FarmIDs(), Dates: []timex.Day{e.Date}, Sections: []string{mv.DinCode, mv.ToCode},
		RecordTypes: []string{recordTypeTransfer}, Author: &tx.Principal.Name, At: at, Summary: summary, Corrected: e.Corrected || correction,
	})}
	return Saved{
		Response: EntryWriteResponse{Entry: ref, Warnings: []httpx.Warning{}, Toast: toast, Alive: &alive, AsOf: at},
		Audit: audit.Row{
			Reason: motiv, SameDayAuthor: !correction, RecordTypes: []string{recordTypeTransfer}, Summary: &summary,
			Changes: fieldChanges(diffs), OldValues: updateSnapshot{Snapshot: stored.Rows, Corrected: e.Corrected},
			NewValues: transferAuditOf(e, mv, from, to, v),
		},
		Events: append(events, f.countsEvent(e)...),
	}, nil
}

// transferDiff is the diff of two Transfer states old → new (the undo's): the
// counts that differ, with the codes of the entry's sections.
func transferDiff(old, new StoredEntry) []fieldDiff {
	mv, _ := transferOf(old.Rows.BirdEvents) // the live rows passed the shape check (Stored)
	return transferDiffs(mv.DinCode, mv.ToCode, old.Transfer(), new.Transfer())
}

// transferDiffs are the counts of a transfer that differ, ♀ then ♂, old → new
// (§4.10 changes): "H5.1 → H1 ♀" with the key of messages.AuditKeyTransfer.
func transferDiffs(from, to string, old, new TransferValues) []fieldDiff {
	var out []fieldDiff
	for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
		o, n := old.count(sex), new.count(sex)
		if o == n {
			continue
		}
		out = append(out, fieldDiff{Label: messages.TransferLabel(from, to, sex), Change: audit.Change{
			Key: messages.AuditKeyTransfer(from, to, sex), Field: string(sex), Sex: sex,
			Old: audit.Int(int64(o)), New: audit.Int(int64(n)),
		}})
	}
	return out
}

// planTransferRows is the bird rows of a Transfer PUT (M7-D8) and the figures
// after it: per sex whose count changes, a count to 0 soft-deletes both rows, a
// count from 0 inserts a pair (returned in inserts, TransferInsertBirdEvents),
// any other change is written in place on both rows (writes). after is the
// sex's rows the entry holds after the change, for moveOf.
func planTransferRows(rows []SnapshotBird, mv transferMove, cur, v TransferValues, e LockedEntry, peer uuid.UUID) (after []SnapshotBird, writes rowWrites, inserts []transferRow, err error) {
	for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
		n := v.count(sex)
		if n > 0 {
			after = append(after,
				SnapshotBird{SectionID: mv.Din, Section: mv.DinCode, Sex: sex, Type: dbq.BirdEventTypeTransfer, Qty: int32(-n)},
				SnapshotBird{SectionID: mv.To, Section: mv.ToCode, Sex: sex, Type: dbq.BirdEventTypeTransfer, Qty: int32(n)})
		}
		o := cur.count(sex)
		if o == n {
			continue
		}
		if n > 0 && o > 0 { // changed in place: both rows keep their ids
			out, in := liveRow(rows, mv.Din, sex), liveRow(rows, mv.To, sex)
			if out == nil || in == nil {
				return nil, rowWrites{}, nil, httpx.Stale()
			}
			writes.updateBirds = append(writes.updateBirds, birdUpdate{ID: out.ID, Qty: int32(-n)}, birdUpdate{ID: in.ID, Qty: int32(n)})
			continue
		}
		if n == 0 { // the pair goes: both rows soft-deleted
			out, in := liveRow(rows, mv.Din, sex), liveRow(rows, mv.To, sex)
			if out == nil || in == nil {
				return nil, rowWrites{}, nil, httpx.Stale()
			}
			writes.deleteBirds = append(writes.deleteBirds, out.ID, in.ID)
			continue
		}
		inserts = append(inserts,
			transferRow{FarmID: e.FarmID, SectionID: mv.Din, Sex: sex, Qty: -n, PeerSectionID: mv.To},
			transferRow{FarmID: peer, SectionID: mv.To, Sex: sex, Qty: n, PeerSectionID: mv.Din})
	}
	return after, writes, inserts, nil
}

// liveRow is the live row of section and sex in rows, nil when there is none.
func liveRow(rows []SnapshotBird, section uuid.UUID, sex dbq.Sex) *SnapshotBird {
	for i := range rows {
		if rows[i].SectionID == section && rows[i].Sex == sex {
			return &rows[i]
		}
	}
	return nil
}

// transferRefusals is §6.1 on the Transfer's pairs that went below 0 (M7-D4,
// Q9): the Din section raised (the Corectează removal form, "H5.1 ♀ 1 200: ar
// lăsa −200 găini azi, 18.11.2026. Scrie cel mult 1 000." and the §6.1 banner),
// the În section lowered (inflowRefusal, with inFarm its farm's name). The
// refusals carry the request path ("values.F") and the first one's banner is
// returned.
func transferRefusals(ctx context.Context, tx *ChangeTx, bad []ledger.Negative, mv transferMove, v TransferValues, action messages.CountAction, inFarm string) ([]httpx.Refusal, string, error) {
	var out []httpx.Refusal
	banner := ""
	for _, n := range bad {
		typed := v.count(n.Sex)
		var (
			r httpx.Refusal
			b string
		)
		if n.SectionID == mv.Din {
			most := typed + n.MinAliveEnd
			if most < 0 { // no count of this removal keeps the section ≥ 0 (the M5 bound's floor)
				most = 0
			}
			first, last, low := n.FirstDate, n.LastDate, n.MinAliveEnd
			r = httpx.Refusal{
				Field: string(n.Sex), SectionCode: n.Code, Sex: string(n.Sex), Max: &most,
				FirstNegativeDate: &first, LastNegativeDate: &last, MinAliveEnd: &low,
				Message: messages.RemovalBound(n.Code, n.Sex, typed, n.LastDate, n.MinAliveEnd, tx.Today, most),
			}
			b = messages.NegativeBanner(action, n.Code, n.Sex, n.FirstDate, n.FirstAliveEnd, n.TodayAliveEnd, tx.Today)
		} else {
			var err error
			r, b, err = inflowRefusal(ctx, tx, n, typed, inFarm, action)
			if err != nil {
				return nil, "", err
			}
		}
		r.Field = "values." + r.Field
		out = append(out, r)
		if banner == "" {
			banner = b
		}
	}
	return out, banner, nil
}

// transferFarmNames are the names of a transfer's Din farm (the entry's own) and
// its În farm (the peer; the same farm within one).
func transferFarmNames(ctx context.Context, q *dbq.Queries, e LockedEntry) (from, to string, err error) {
	from, err = q.LedgerFarmName(ctx, e.FarmID)
	if err != nil {
		return "", "", err
	}
	to = from
	if peer := transferPeer(e); peer != e.FarmID {
		to, err = q.LedgerFarmName(ctx, peer)
		if err != nil {
			return "", "", err
		}
	}
	return from, to, nil
}

// transferToLabel is the În side of a transfer's Toast and Jurnal: the section
// alone within a farm, "Telița H2" between farms (as the create names it).
func transferToLabel(e LockedEntry, mv transferMove, toFarm string) string {
	if transferPeer(e) == e.FarmID {
		return mv.ToCode
	}
	return toFarm + " " + mv.ToCode
}

// transferJournal is the Jurnal name of a transfer: "Transfer · H7.2 → H7.1"
// within a farm, "Transfer · Telița → Hîrbovăț · 2 secțiuni" between farms.
func transferJournal(e LockedEntry, mv transferMove, from, to string) string {
	if transferPeer(e) == e.FarmID {
		return messages.JournalTransfer([]string{mv.DinCode}, []string{mv.ToCode})
	}
	return messages.JournalTransferFarms(from, to, 2)
}

// transferAuditOf is a transfer's audit new_values after an update (the create's
// shape, transferAuditValues).
func transferAuditOf(e LockedEntry, mv transferMove, from, to string, v TransferValues) transferAuditValues {
	return transferAuditValues{
		Date: e.Date,
		From: transferAuditSide{FarmID: e.FarmID, Farm: from, Section: mv.DinCode},
		To:   transferAuditSide{FarmID: transferPeer(e), Farm: to, Section: mv.ToCode},
		F:    v.count(dbq.SexF), M: v.count(dbq.SexM),
	}
}
