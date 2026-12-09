package entries_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// seededSaleOf is the seed's sale of Hîrbovăț on 18.11.2026.
func seededSaleOf(t *testing.T, d *testdb.DB, farm uuid.UUID) uuid.UUID {
	t.Helper()
	var sale uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select id from entry where farm_id = $1 and kind = 'sale' and date = $2`,
		farm, testdb.Today).Scan(&sale); err != nil {
		t.Fatalf("the seeded sale of 18.11: %v", err)
	}
	return sale
}

// T8 criterion 2 on the dev seed: the 18.11 sale's entry read is its values
// (buyer and note null, H6.1 676 · 201, H6.2 1 155 · 88) and its sections H6.1,
// H6.2; its author may edit and delete it.
func TestReadEntrySeededSale(t *testing.T) {
	d := testdb.NewSeeded(t)
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	ion := seededUser(t, d.App, "ion.rusu")
	ids := seededSectionIDs(t, d, hirbovat)
	sale := seededSaleOf(t, d, hirbovat)

	got, err := svc.ReadEntry(t.Context(), ion, sale)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(got.Values)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"farmId":"` + hirbovat.String() + `","date":"2026-11-18","buyer":null,"note":null,"rows":[` +
		`{"sectionId":"` + ids["H6.1"].String() + `","F":676,"M":201},` +
		`{"sectionId":"` + ids["H6.2"].String() + `","F":1155,"M":88}]}`
	if string(b) != want {
		t.Errorf("values\n got %s\nwant %s", b, want)
	}
	codes := []string{}
	for _, s := range got.Sections {
		codes = append(codes, s.Code)
	}
	if !slices.Equal(codes, []string{"H6.1", "H6.2"}) {
		t.Errorf("sections = %v", codes)
	}
	if !got.Actions.Edit || !got.Actions.Delete {
		t.Errorf("actions = %+v", got.Actions)
	}
}

// T8 criterion 3 on the dev seed (S10 boards): the owner's dry run of the delete
// of the 18.11 sale names it with its signed counts and the farm's birds before
// → after; the owner's delete with a Motiv answers the delete Toast and the
// farm's birds; the same owner's restore the same day brings them back.
func TestDeleteSeededSale(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	owner := seededUser(t, d.App, "proprietar")
	sale := seededSaleOf(t, d, hirbovat)

	res, err := svc.DeleteEntry(ctx, owner, sale, entries.DeleteRequest{DryRun: true})
	p := decodeResult[entries.CorrectionPreview](t, res, err)
	want := "Se șterge vânzarea introdusă de Ion Rusu la 13:16: ♀ −1 831 · ♂ −289 · H6.1, H6.2. " +
		"Păsări în viață azi în Hîrbovăț: ♀ 12 561 → ♀ 14 392 · ♂ 794 → ♂ 1 083. Ștergerea rămâne în Istoric modificări."
	if len(p.Effects) < 1 || p.Effects[0] != want {
		t.Errorf("preview %s", res.Body)
	}

	reason := "Vânzare dublată."
	res, err = svc.DeleteEntry(ctx, owner, sale, entries.DeleteRequest{Reason: &reason})
	w := decodeResult[entries.EntryWriteResponse](t, res, err)
	if w.Toast != "Vânzare ștearsă · 18.11.2026 · ♀ 1 831 · ♂ 289 · Hîrbovăț" ||
		w.Alive == nil || *w.Alive != (httpx.SexPair[int]{F: 14392, M: 1083}) {
		t.Errorf("delete %s", res.Body)
	}

	res, err = svc.RestoreEntry(ctx, owner, sale)
	w = decodeResult[entries.EntryWriteResponse](t, res, err)
	if w.Toast != "Vânzare restaurată · 18.11.2026 · ♀ 1 831 · ♂ 289 · Hîrbovăț" ||
		w.Alive == nil || *w.Alive != (httpx.SexPair[int]{F: 12561, M: 794}) {
		t.Errorf("restore %s", res.Body)
	}
}

// T8 criterion 3 on the dev seed: Ion Rusu undoes his own sale of today while
// it is the entry's latest action: the undo Toast of a Vânzare.
func TestSaleSeededUndo(t *testing.T) {
	d := testdb.NewSeeded(t)
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	ion := seededUser(t, d.App, "ion.rusu")
	ids := seededSectionIDs(t, d, hirbovat)

	res, err := seededSale(t, svc, ion, hirbovat, ids, []saleCount{{"H5.1", 3, 0}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var created entries.MoveWriteResponse
	if err := json.Unmarshal(res.Body, &created); err != nil {
		t.Fatal(err)
	}

	res, err = svc.UndoEntry(t.Context(), ion, created.Entry.ID)
	w := decodeResult[entries.EntryWriteResponse](t, res, err)
	if w.Toast != "Vânzare anulată · 18.11.2026" {
		t.Errorf("undo %s", res.Body)
	}
}
