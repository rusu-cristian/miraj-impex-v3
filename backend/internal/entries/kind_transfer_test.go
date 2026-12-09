package entries

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// readEntry is entry id as BuildEntryRead answers it for p on the fixture's
// clock.
func (f *transferFixture) readEntry(p auth.Principal, id uuid.UUID) (EntryReadResponse, error) {
	f.t.Helper()
	return BuildEntryRead(context.Background(), f.d.App, EntryReadInput{
		Principal: p, EntryID: id, Today: trNov18, Now: f.d.Clock.Now(),
	})
}

// liveSince are the live_event types written after the first n ones.
func (f *transferFixture) liveSince(n int) []string {
	f.t.Helper()
	all := f.column(`select type from live_event order by id`)
	return all[n:]
}

// T8 criterion 2: an app transfer's entry read is its values (date, Din, În,
// F, M) and its sections Din then În, whatever the tree order of the sections.
func TestTransferReadValues(t *testing.T) {
	f := newTransferFixture(t)
	resp, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 50)

	got, err := f.readEntry(f.ion, resp.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(got.Values)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"date":"2026-11-17","fromSectionId":"%s","toSectionId":"%s","F":200,"M":50}`, f.sec["H5.1"], f.sec["H1"])
	if string(b) != want {
		t.Errorf("values\n got %s\nwant %s", b, want)
	}
	codes := []string{}
	for _, s := range got.Sections {
		codes = append(codes, s.Code)
	}
	if !slices.Equal(codes, []string{"H5.1", "H1"}) {
		t.Errorf("sections = %v", codes)
	}

	// The way back: the În section (H5.1) sorts before the Din section (H1) in the
	// tree, and the sections must still read Din first.
	back, _ := f.save(f.ion, trNov18, "H1", "H5.1", 200, 0)
	got, err = f.readEntry(f.ion, back.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	codes = codes[:0]
	for _, s := range got.Sections {
		codes = append(codes, s.Code)
	}
	if !slices.Equal(codes, []string{"H1", "H5.1"}) {
		t.Errorf("back sections = %v", codes)
	}
}

// T8 criterion 1 (Q7): rows that are not one Din and one În pair with matching
// counts are not a served shape: LoadStored wraps ErrKindNotServed, and every
// entry route answers 404.
func TestTransferShapeNotServed(t *testing.T) {
	cases := []struct {
		name string
		rows [][4]any // section code, sex, qty, type
	}{
		{"one row", [][4]any{{"H5.1", "F", -5, "transfer"}}},
		{"unpaired sex", [][4]any{{"H5.1", "F", -5, "transfer"}, {"H1", "F", 5, "transfer"}, {"H1", "M", 3, "transfer"}}},
		{"counts differ", [][4]any{{"H5.1", "F", -5, "transfer"}, {"H1", "F", 4, "transfer"}}},
		{"two Din sections", [][4]any{{"H5.1", "F", -5, "transfer"}, {"H5.2", "M", -3, "transfer"}, {"H1", "F", 5, "transfer"}, {"H1", "M", 3, "transfer"}}},
		{"two rows of a sex", [][4]any{{"H5.1", "F", -5, "transfer"}, {"H5.1", "F", -1, "transfer"}, {"H1", "F", 6, "transfer"}}},
		{"a sexing error row", [][4]any{{"H5.1", "F", -5, "transfer"}, {"H1", "F", 5, "sexing_error"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newTransferFixture(t)
			e := f.id(`insert into entry (kind, farm_id, peer_farm_id, date, created_by, created_at)
				values ('transfer', $1, $2, $3, $4, $5) returning id`, f.farmA, f.farmB, trNov17, f.ion.UserID, f.d.Clock.Now())
			for _, r := range tc.rows {
				farm := f.farmA // H5.1 and H5.2 are Hîrbovăț's, H1 is Telița's
				if r[0] == "H1" {
					farm = f.farmB
				}
				f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, $5, $6, $7)`,
					e, farm, f.sec[r[0].(string)], trNov17, r[1], r[3], r[2])
			}
			if _, err := LoadStored(context.Background(), f.d.App, e, dbq.EntryKindTransfer, f.farmA, trNov17); !errors.Is(err, ErrKindNotServed) {
				t.Fatalf("LoadStored: %v, want ErrKindNotServed", err)
			}
			_, err := f.readEntry(f.ion, e)
			wantCode(t, err, 404, httpx.CodeNotFound)
			_, err = f.svc.DeleteEntry(context.Background(), f.ion, e, DeleteRequest{DryRun: true})
			wantCode(t, err, 404, httpx.CodeNotFound)
		})
	}
}

// T8 criterion 2: the sections of a transfer are not a sex's count of another
// section: a section on a delete is a 400 out_of_range on sectionId (D98).
func TestTransferSectionOutOfRange(t *testing.T) {
	f := newTransferFixture(t)
	resp, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	din := f.sec["H5.1"]
	_, err := f.svc.DeleteEntry(context.Background(), f.ion, resp.Entry.ID, DeleteRequest{SectionID: &din, DryRun: true})
	body := wantCode(t, err, 400, httpx.CodeValidation)
	if len(body.Issues) != 1 || body.Issues[0].Path != "sectionId" || body.Issues[0].Code != httpx.IssueOutOfRange {
		t.Errorf("issues = %+v", body.Issues)
	}
}

// T8 criterion 4: an undo of the transfer that opened Telița's cycle removes
// the cycle (cycle_auto_close "Ciclu anulat · …", cycle.closed) and emits one
// counts.changed per farm. A delete and a restore of it close and reopen the
// cycle the same way.
func TestTransferCycleUndoDeleteRestore(t *testing.T) {
	f := newTransferFixture(t)
	ctx := context.Background()
	telita := func() []string {
		return f.column(`select concat_ws(' ', start_date::text, started_by::text, coalesce(end_date::text, '-'))
			from cycle where farm_id = $1 order by start_date`, f.farmB)
	}

	// Undo of the create (the author, today): the cycle Telița opened is removed.
	resp, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	if got := telita(); !slices.Equal(got, []string{"2026-11-17 auto -"}) {
		t.Fatalf("Telița cycle after the save = %v", got)
	}
	before := len(f.column(`select type from live_event order by id`))
	if _, err := f.svc.UndoEntry(ctx, f.ion, resp.Entry.ID); err != nil {
		t.Fatal(err)
	}
	if got := telita(); len(got) != 0 {
		t.Errorf("Telița cycle after the undo = %v", got)
	}
	if got := f.column(`select summary from audit_log where action = 'cycle_auto_close' order by id`); !slices.Equal(got, []string{"Ciclu anulat · Seria 2026"}) {
		t.Errorf("cycle audit after the undo = %v", got)
	}
	if got := f.liveSince(before); !slices.Contains(got, "cycle.closed") || occurrences(got, "counts.changed") != 2 {
		t.Errorf("live after the undo = %v", got)
	}

	// Delete (the author, today, no Motiv) and restore: the cycle closes, then opens again.
	resp, _ = f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	before = len(f.column(`select type from live_event order by id`))
	if _, err := f.svc.DeleteEntry(ctx, f.ion, resp.Entry.ID, DeleteRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := f.liveSince(before); !slices.Contains(got, "entry.deleted") || occurrences(got, "counts.changed") != 2 {
		t.Errorf("live after the delete = %v", got)
	}
	before = len(f.column(`select type from live_event order by id`))
	if _, err := f.svc.RestoreEntry(ctx, f.ion, resp.Entry.ID); err != nil {
		t.Fatal(err)
	}
	if got := telita(); !slices.Equal(got, []string{"2026-11-17 auto -"}) {
		t.Errorf("Telița cycle after the restore = %v", got)
	}
	if got := f.liveSince(before); !slices.Contains(got, "cycle.opened") || occurrences(got, "counts.changed") != 2 {
		t.Errorf("live after the restore = %v", got)
	}
}

// occurrences is how many of xs equal s.
func occurrences(xs []string, s string) int {
	n := 0
	for _, x := range xs {
		if x == s {
			n++
		}
	}
	return n
}

// aliveOf decodes the `alive` of a delete, restore or undo answer.
func aliveOf(t *testing.T, res Result, err error) httpx.SexPair[int] {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var got EntryWriteResponse
	trDecode(t, res.Body, &got)
	if got.Alive == nil {
		t.Fatalf("no alive in %s", res.Body)
	}
	return *got.Alive
}

// COR-1: a cross-farm transfer's rows are opposite on its two farms, so the
// `alive` of its delete, restore and undo is the entry's own farm's (Hîrbovăț,
// the source), not the net of both.
func TestTransferRemovalAliveIsTheEntryFarms(t *testing.T) {
	f := newTransferFixture(t)
	ctx := context.Background()
	atSource := httpx.SexPair[int]{F: 1500, M: 150} // Hîrbovăț before the move
	moved := httpx.SexPair[int]{F: 1300, M: 150}    // after 200 ♀ left for Telița

	resp, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	res, err := f.svc.DeleteEntry(ctx, f.ion, resp.Entry.ID, DeleteRequest{})
	if got := aliveOf(t, res, err); got != atSource {
		t.Errorf("delete alive %+v, want %+v", got, atSource)
	}
	res, err = f.svc.RestoreEntry(ctx, f.ion, resp.Entry.ID)
	if got := aliveOf(t, res, err); got != moved {
		t.Errorf("restore alive %+v, want %+v", got, moved)
	}
	second, _ := f.save(f.ion, trNov17, "H5.2", "H2", 100, 0)
	res, err = f.svc.UndoEntry(ctx, f.ion, second.Entry.ID)
	if got := aliveOf(t, res, err); got != moved {
		t.Errorf("undo alive %+v, want %+v", got, moved)
	}
}

// SEC-2: a vet who authored a Transfer today still may not delete, undo or
// restore it (manager and owner only, as the create); nothing is written.
func TestTransferRemovalRefusesVet(t *testing.T) {
	f := newTransferFixture(t)
	ctx := context.Background()
	resp, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	f.exec(`update entry set created_by = $1 where id = $2`, f.vet.UserID, resp.Entry.ID)
	deleted, _ := f.save(f.ion, trNov17, "H5.2", "H2", 10, 0)
	if _, err := f.svc.DeleteEntry(ctx, f.ion, deleted.Entry.ID, DeleteRequest{}); err != nil {
		t.Fatal(err)
	}
	f.exec(`update entry set created_by = $1 where id = $2`, f.vet.UserID, deleted.Entry.ID)

	for name, call := range map[string]func() error{
		"delete":  func() error { _, err := f.svc.DeleteEntry(ctx, f.vet, resp.Entry.ID, DeleteRequest{}); return err },
		"undo":    func() error { _, err := f.svc.UndoEntry(ctx, f.vet, resp.Entry.ID); return err },
		"restore": func() error { _, err := f.svc.RestoreEntry(ctx, f.vet, deleted.Entry.ID); return err },
	} {
		var he *httpx.Error
		if err := call(); !errors.As(err, &he) || he.Status != 403 {
			t.Errorf("%s by a vet: %v, want 403", name, err)
		}
	}
	if got := f.column(`select id::text from entry where id = $1 and deleted_at is null`, resp.Entry.ID); len(got) != 1 {
		t.Errorf("the refused vet changed the entry: %v", got)
	}
}
