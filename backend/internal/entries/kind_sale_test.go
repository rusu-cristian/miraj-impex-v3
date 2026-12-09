package entries

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// readEntry is entry id as BuildEntryRead answers it for p on the fixture's
// clock.
func (f *saleFixture) readEntry(p auth.Principal, id uuid.UUID) (EntryReadResponse, error) {
	f.t.Helper()
	return BuildEntryRead(context.Background(), f.d.App, EntryReadInput{
		Principal: p, EntryID: id, Today: nov18, Now: f.d.Clock.Now(),
	})
}

// T8 criterion 2: a sale's entry read is its values (the farm, the date, the
// buyer and the note trimmed, a blank note null, the counts per section in tree
// order, a sex with no count null).
func TestSaleReadValues(t *testing.T) {
	f := newSaleFixture(t)
	buyer, note := "  Ion Cumpărător  ", "   "
	res, err := f.sale(f.ion, SaleCreateRequest{SaleValues: SaleValues{
		FarmID: f.farmA, Date: nov18, Buyer: &buyer, Note: &note,
		Rows: []SaleRow{{SectionID: f.sec["H6.2"], F: dnum(3)}, {SectionID: f.sec["H6.1"], F: dnum(10), M: dnum(5)}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := moveAnswer(t, res.Body).Entry.ID

	got, err := f.readEntry(f.ion, id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(got.Values)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"farmId":"%s","date":"2026-11-18","buyer":"Ion Cumpărător","note":null,`+
		`"rows":[{"sectionId":"%s","F":10,"M":5},{"sectionId":"%s","F":3,"M":null}]}`,
		f.farmA, f.sec["H6.1"], f.sec["H6.2"])
	if string(b) != want {
		t.Errorf("values\n got %s\nwant %s", b, want)
	}
	if len(got.Sections) != 2 || got.Sections[0].Code != "H6.1" || got.Sections[1].Code != "H6.2" {
		t.Errorf("sections = %+v", got.Sections)
	}
}

// T8 criterion 3 (in-package form): the delete Dialog of a sale names its signed
// counts, sections and the farm's birds today before → after; the delete, the
// restore by the same author and an undo of the create carry their Toasts, and
// the alive birds move back and forth.
func TestSaleDeleteRestoreUndo(t *testing.T) {
	f := newSaleFixture(t)
	res, err := f.sale(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 10, 5), saleRow(f.sec["H6.2"], 3, 0)))
	if err != nil {
		t.Fatal(err)
	}
	id := moveAnswer(t, res.Body).Entry.ID

	dry, err := f.svc.DeleteEntry(context.Background(), f.ion, id, DeleteRequest{DryRun: true})
	if err != nil {
		t.Fatalf("dry run error: %v", err)
	}
	p := delDecode[CorrectionPreview](t, dry)
	wantEffect := "Se șterge vânzarea introdusă de Ion Rusu la 12:00: ♀ −13 · ♂ −5 · H6.1, H6.2. " +
		"Păsări în viață azi în Hîrbovăț: ♀ 337 → ♀ 350 · ♂ 30 → ♂ 35. Ștergerea rămâne în Istoric modificări."
	if err != nil || len(p.Effects) < 1 || p.Effects[0] != wantEffect {
		t.Fatalf("dry run: %v %s", err, dry.Body)
	}

	res, err = f.svc.DeleteEntry(context.Background(), f.ion, id, DeleteRequest{})
	w := delDecode[EntryWriteResponse](t, res)
	if err != nil || w.Toast != "Vânzare ștearsă · 18.11.2026 · ♀ 13 · ♂ 5 · Hîrbovăț" ||
		w.Alive == nil || *w.Alive != (httpx.SexPair[int]{F: 350, M: 35}) {
		t.Fatalf("delete: %v %s", err, res.Body)
	}

	res, err = f.svc.RestoreEntry(context.Background(), f.ion, id)
	w = delDecode[EntryWriteResponse](t, res)
	if err != nil || w.Toast != "Vânzare restaurată · 18.11.2026 · ♀ 13 · ♂ 5 · Hîrbovăț" ||
		w.Alive == nil || *w.Alive != (httpx.SexPair[int]{F: 337, M: 30}) {
		t.Fatalf("restore: %v %s", err, res.Body)
	}

	// The author's own sale of today, undone while it is still the latest action:
	// the Toast of an undo of a create.
	res, err = f.sale(f.ion, f.saleReq(saleRow(f.sec["H6.2"], 2, 0)))
	if err != nil {
		t.Fatal(err)
	}
	second := moveAnswer(t, res.Body).Entry.ID
	res, err = f.svc.UndoEntry(context.Background(), f.ion, second)
	w = delDecode[EntryWriteResponse](t, res)
	if err != nil || w.Toast != "Vânzare anulată · 18.11.2026" {
		t.Fatalf("undo: %v %s", err, res.Body)
	}
	if rows, deleted, _ := f.liveRows(second); rows != 0 || !deleted {
		t.Errorf("after the undo: %d live rows, deleted %v", rows, deleted)
	}
}

// liveRows counts a sale's live child rows and reports whether the entry is
// deleted.
func (f *saleFixture) liveRows(e uuid.UUID) (rows int, deleted bool, reason *string) {
	f.t.Helper()
	var r *string
	if err := f.d.App.QueryRow(context.Background(), `select
		(select count(*) from bird_event where entry_id = $1 and deleted_at is null),
		deleted_at is not null, delete_reason from entry where id = $1`, e).Scan(&rows, &deleted, &r); err != nil {
		f.t.Fatal(err)
	}
	return rows, deleted, r
}

// T8 criterion 5 (level 1 of the kind): a sale's section on a delete is a 400
// out_of_range on sectionId.
func TestSaleSectionOutOfRange(t *testing.T) {
	f := newSaleFixture(t)
	res, err := f.sale(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 10, 0)))
	if err != nil {
		t.Fatal(err)
	}
	id := moveAnswer(t, res.Body).Entry.ID
	h61 := f.sec["H6.1"]
	_, err = f.svc.DeleteEntry(context.Background(), f.ion, id, DeleteRequest{SectionID: &h61, DryRun: true})
	body := wantCode(t, err, 400, httpx.CodeValidation)
	if len(body.Issues) != 1 || body.Issues[0].Path != "sectionId" || body.Issues[0].Code != httpx.IssueOutOfRange {
		t.Errorf("issues = %+v", body.Issues)
	}
}
