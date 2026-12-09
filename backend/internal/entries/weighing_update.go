package entries

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"net/http"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Cântărire adapter of PUT /api/entries/{id} and of the undo of its update
// (§7.8, §6.9, §6.15, M9-D5): the mean weight, CV, uniformity and sample size
// are editable (an optional one may be cleared); the farm, date, section and
// sex are the entry's key and are not (D101, 400 on the path). A weighing
// moves no birds: no CheckCounts, no counts event.

// WeighingUpdateRequest is a PUT of a Cântărire entry.
type WeighingUpdateRequest = EntryUpdateRequest[WeighingValues]

// updateWeighing decodes and checks a weighing PUT: decode (64 KiB) → role →
// the farm's sections → level 1 → service.
func (h *Handler) updateWeighing(w http.ResponseWriter, r *http.Request, p auth.Principal, t updateTarget) (Result, error) {
	req, err := httpx.Decode[WeighingUpdateRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		return Result{}, err
	}
	if err := checkWriter(p, t.FarmID); err != nil {
		return Result{}, err
	}
	refs, err := h.svc.WeighingRefs(r.Context(), t.FarmID)
	if err != nil {
		return Result{}, err
	}
	var v httpx.Validator
	validateWeighingUpdate(&v, req, t, refs)
	if err := v.Err(); err != nil {
		return Result{}, err
	}
	return h.svc.UpdateWeighing(r.Context(), p, t.ID, req)
}

// validateWeighingUpdate is the level-1 check of a weighing PUT (§7.0b):
// validateHead (ifVersion, farm and date equal to the stored ones), the values
// as a create checks them with every path under "values.", validateTail.
func validateWeighingUpdate(v *httpx.Validator, r WeighingUpdateRequest, t updateTarget, refs WeighingRefs) {
	r.validateHead(v, t, r.Values.FarmID, r.Values.Date)
	var values httpx.Validator
	r.Values.validate(&values, refs, true)
	addIssuesUnder(v, "values.", values)
	r.validateTail(v)
}

// UpdateWeighing edits or corrects weighing entry id for p on the change
// runner (M9-D5); req must have passed validateWeighingUpdate. The author on
// the creation day edits (no Motiv, the create's Toast); a manager on own
// farms or the owner corrects (Motiv required, "Corecție salvată · …"). A dry
// run answers 200 CorrectionPreview and rolls back.
func (s *Service) UpdateWeighing(ctx context.Context, p auth.Principal, id uuid.UUID, req WeighingUpdateRequest) (Result, error) {
	if err := checkWriter(p, uuid.Nil); err != nil {
		return Result{}, err
	}
	return s.runner.Change(ctx, p, ChangeSpec{
		EntryID: id, Action: dbq.AuditActionUpdate, DryRun: req.DryRun, Meta: req.meta(), Allow: allowUpdate(p),
	}, func(ctx context.Context, tx *ChangeTx) (Saved, error) {
		return planWeighingUpdate(ctx, tx, req)
	})
}

// planWeighingUpdate is the weighing adapter's plan of a PUT (UpdateWeighing):
// the key must be the stored one (400 on the path), the diff of the four
// values (none → 422 "Nu ai schimbat nicio cifră."), the Motiv of a
// correction, W4 against the guide on the new mean, the row changed in place.
func planWeighingUpdate(ctx context.Context, tx *ChangeTx, req WeighingUpdateRequest) (Saved, error) {
	e := tx.Entry
	v := req.Values
	if e.Kind != dbq.EntryKindWeighing {
		return Saved{}, httpx.NotFound()
	}
	if err := checkUpdateHead(tx, v.FarmID, v.Date, req.IfVersion); err != nil {
		return Saved{}, err
	}
	stored, err := tx.Stored(ctx)
	if err != nil {
		return Saved{}, err
	}
	if len(stored.Rows.Weighings) != 1 {
		return Saved{}, httpx.Stale() // a weighing entry holds exactly one live row
	}
	cur := stored.Rows.Weighings[0]
	var key httpx.Validator
	key.Check(v.SectionID == cur.SectionID, "values.sectionId", httpx.IssueOutOfRange, messages.InvalidData())
	key.Check(v.Sex == cur.Sex, "values.sex", httpx.IssueOutOfRange, messages.InvalidData())
	if err := key.Err(); err != nil {
		return Saved{}, err
	}
	if v.AvgWeightG == nil { // validateWeighingUpdate guarantees it
		return Saved{}, httpx.Validation(httpx.Issue{Path: "values.avgWeightG", Code: httpx.IssueRequired, Message: messages.WeighingWeightRequired()})
	}
	target := cur
	target.AvgWeightG, target.CvPct, target.UniformityPct = *v.AvgWeightG, v.CvPct, v.UniformityPct
	target.SampleSize = nil
	if v.SampleSize != nil {
		n := int32(v.SampleSize.Decimal().IntPart())
		target.SampleSize = &n
	}
	diffs := diffWeighing(cur, target)
	correction := !tx.Actions.Editable

	preview := func(p CorrectionPreview) (Saved, error) {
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

	warnings, err := weighingUpdateWarnings(ctx, tx, target)
	if err != nil {
		return Saved{}, err
	}
	if err := writeWeighing(ctx, tx, target); err != nil {
		return Saved{}, err
	}
	ref, err := tx.UpdateHeader(ctx, e.VersionAt, e.Corrected || correction)
	if err != nil {
		return Saved{}, err
	}
	if tx.DryRun {
		return Saved{}, tx.Preview(newCorrectionPreview(CorrectionPreview{Changes: fieldChanges(diffs), Warnings: warnings}))
	}

	toast := fieldsCorrected(diffs)
	if !correction { // an author edit: the create's Toast (Q15)
		toast = messages.WeighingSaved(cur.Section, cur.Sex, target.AvgWeightG.Decimal())
	}
	summary := messages.JournalWeighing([]string{cur.Section})
	at := timex.At(tx.Now)
	var motiv *string
	if correction {
		motiv = &reason
	}
	return Saved{
		Response: EntryWriteResponse{Entry: ref, Warnings: warnings, Toast: toast, AsOf: at},
		Audit: audit.Row{
			Reason: motiv, SameDayAuthor: !correction, RecordTypes: []string{recordTypeWeighing}, Summary: &summary,
			Changes: fieldChanges(diffs), OldValues: updateSnapshot{Snapshot: stored.Rows, Corrected: e.Corrected},
			NewValues: weighingAuditRow{
				Section: cur.Section, Sex: cur.Sex, AvgWeightG: target.AvgWeightG, CvPct: target.CvPct,
				UniformityPct: target.UniformityPct, SampleSize: int32Num(target.SampleSize),
			},
		},
		Events: []live.Event{live.EntryUpdated(live.EntryPayload{
			EntryID: e.ID, Kind: e.Kind, FarmIDs: e.FarmIDs(), Dates: []timex.Day{e.Date}, Sections: []string{cur.Section},
			RecordTypes: []string{recordTypeWeighing}, Author: &tx.Principal.Name, At: at, Summary: summary,
			Corrected: e.Corrected || correction,
		})},
	}, nil
}

// weighingUpdateWarnings is W4 on the weighing's new mean: the WEIGHT_GUIDE
// warning when it is off the guide by more than the tolerance (the save goes
// on), none without a guide figure.
func weighingUpdateWarnings(ctx context.Context, tx *ChangeTx, w SnapshotWeighing) ([]httpx.Warning, error) {
	e := tx.Entry
	head, ok, err := loadWeighingHead(ctx, tx.Tx, e.FarmID, e.Date)
	if err != nil {
		return nil, err
	}
	warnings := []httpx.Warning{}
	if !ok || head.Age == nil {
		return warnings, nil
	}
	avg := w.AvgWeightG.Decimal()
	if warn, ok := weighingGuideWarning(head, head.compare(avg, w.Sex), w.Section, w.Sex, avg); ok {
		warnings = append(warnings, warn)
	}
	return warnings, nil
}

// planUndoWeighingUpdate puts a weighing back as before (the update's
// old_values, Q8): its four values. The row must still be the one before, by
// id; else 409 STALE.
func planUndoWeighingUpdate(ctx context.Context, tx *ChangeTx, before updateSnapshot) (Saved, error) {
	e := tx.Entry
	now, err := tx.Stored(ctx)
	if err != nil {
		return Saved{}, err
	}
	if len(before.Weighings) != 1 || len(now.Rows.Weighings) != 1 || before.Weighings[0].ID != now.Rows.Weighings[0].ID {
		return Saved{}, httpx.Stale()
	}
	cur, back := now.Rows.Weighings[0], before.Weighings[0]
	diffs := diffWeighing(cur, back)
	if err := writeWeighing(ctx, tx, back); err != nil {
		return Saved{}, err
	}
	ref, err := tx.UpdateHeader(ctx, e.VersionAt, before.Corrected)
	if err != nil {
		return Saved{}, err
	}
	warnings, err := weighingUpdateWarnings(ctx, tx, back)
	if err != nil {
		return Saved{}, err
	}
	summary := messages.JournalWeighing([]string{back.Section})
	at := timex.At(tx.Now)
	return Saved{
		Response: EntryWriteResponse{Entry: ref, Warnings: warnings, Toast: fieldsUndone(diffs), AsOf: at},
		Audit: audit.Row{
			SameDayAuthor: true, RecordTypes: []string{recordTypeWeighing}, Summary: &summary,
			Changes: fieldChanges(diffs), OldValues: updateSnapshot{Snapshot: now.Rows, Corrected: e.Corrected}, NewValues: before,
		},
		Events: []live.Event{live.EntryUpdated(live.EntryPayload{
			EntryID: e.ID, Kind: e.Kind, FarmIDs: e.FarmIDs(), Dates: []timex.Day{e.Date}, Sections: []string{back.Section},
			RecordTypes: []string{recordTypeWeighing}, Author: &tx.Principal.Name, At: at, Summary: summary,
			Corrected: before.Corrected,
		})},
	}, nil
}

// writeWeighing changes the entry's weighing row in place to w; a row gone
// under the lock is 409 STALE.
func writeWeighing(ctx context.Context, tx *ChangeTx, w SnapshotWeighing) error {
	n, err := tx.Q.EntryUpdateWeighingRow(ctx, dbq.EntryUpdateWeighingRowParams{
		AvgWeightG: w.AvgWeightG.Decimal(), CvPct: nullDecimal(w.CvPct), UniformityPct: nullDecimal(w.UniformityPct),
		SampleSize: w.SampleSize, ID: w.ID, EntryID: tx.Entry.ID,
	})
	if err != nil {
		return fmt.Errorf("entries: update weighing row: %w", err)
	}
	if n != 1 {
		return httpx.Stale()
	}
	return nil
}

// diffWeighing is the diff of a weighing's editable values, old → new (§4.10
// `changes`), in body order: mean weight (one decimal), CV and uniformity
// (two), sample size (a whole number).
func diffWeighing(old, new SnapshotWeighing) []fieldDiff {
	var out []fieldDiff
	add := func(field messages.WeighingField, places int32, o, n *num.Num) {
		ov, nv := audit.OptNumber(o), audit.OptNumber(n)
		if !ov.Equal(nv) {
			out = append(out, fieldDiff{Label: messages.WeighingLabel(old.Section, old.Sex, field), Places: places, Change: audit.Change{
				Key: messages.AuditKeyWeighing(old.Section, old.Sex, field), Field: string(field), Old: ov, New: nv,
			}})
		}
	}
	oa, na := old.AvgWeightG, new.AvgWeightG
	add(messages.FieldWeighAvg, 1, &oa, &na)
	add(messages.FieldWeighCV, 2, old.CvPct, new.CvPct)
	add(messages.FieldWeighUniformity, 2, old.UniformityPct, new.UniformityPct)
	add(messages.FieldWeighSample, 0, int32Num(old.SampleSize), int32Num(new.SampleSize))
	return out
}
