package entries_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// saleCount is one section of a seeded sale: its code and the F and M counts
// (0 writes no row).
type saleCount struct {
	code string
	f, m int64
}

// seededSectionIDs maps the codes of a seeded farm's sections to their ids.
func seededSectionIDs(t *testing.T, d *testdb.DB, farm uuid.UUID) map[string]uuid.UUID {
	t.Helper()
	rows, err := d.App.Query(t.Context(), `select code, id from section where farm_id = $1`, farm)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]uuid.UUID{}
	for rows.Next() {
		var code string
		var id uuid.UUID
		if err := rows.Scan(&code, &id); err != nil {
			t.Fatal(err)
		}
		out[code] = id
	}
	return out
}

// seededSale saves a Vânzare of farm on the seed's today with the counts.
func seededSale(t *testing.T, svc *entries.Service, p auth.Principal, farm uuid.UUID, ids map[string]uuid.UUID,
	counts []saleCount, confirm bool) (entries.Result, error) {
	t.Helper()
	rows := []entries.SaleRow{}
	for _, c := range counts {
		row := entries.SaleRow{SectionID: ids[c.code]}
		if c.f > 0 {
			x := num.FromInt(c.f)
			row.F = &x
		}
		if c.m > 0 {
			x := num.FromInt(c.m)
			row.M = &x
		}
		rows = append(rows, row)
	}
	return svc.CreateSale(t.Context(), p, entries.SaleCreateRequest{
		SaleValues:         entries.SaleValues{FarmID: farm, Date: testdb.Today, Rows: rows},
		ConfirmEmptiesFarm: confirm,
	})
}

// seededErr is the status and envelope of a service error on the seed.
func seededErr(t *testing.T, err error) (int, httpx.APIError) {
	t.Helper()
	var he httpx.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("err = %v, want an envelope error", err)
	}
	return he.HTTPError()
}

// T6 criterion 5 on the dev seed (S10 confirmare): selling every bird of
// Hîrbovăț on 18.11 (the seeded sale of 18.11 is still in) answers 409 with the
// Dialog and writes nothing; with the confirmation it is 201, the Toast and the
// effects of the board, and the cycle Seria 2026 closes on 18.11 (emptied).
func TestSaleSeededConfirm(t *testing.T) {
	d := testdb.NewSeeded(t)
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	ion := seededUser(t, d.App, "ion.rusu")
	ids := seededSectionIDs(t, d, hirbovat)
	all := []saleCount{
		{"H5.1", 4263, 342}, {"H5.2", 4281, 323}, {"H6.1", 3542, 124}, {"H6.2", 475, 5},
	}
	_, err := seededSale(t, svc, ion, hirbovat, ids, all, false)
	status, body := seededErr(t, err)
	wantBody := "Vinzi toate păsările din Hîrbovăț pe 18.11.2026: ♀ 12 561 · ♂ 794. Ferma ajunge la 0 păsări și ciclul ei se închide."
	if status != http.StatusConflict || body.Code != httpx.CodeConfirmRequired ||
		body.Message != "Înregistrează vânzarea și închide ciclul la Hîrbovăț" ||
		body.Dialog == nil || body.Dialog.Title != body.Message || body.Dialog.Body != wantBody {
		t.Fatalf("status %d body %+v", status, body)
	}

	res, err := seededSale(t, svc, ion, hirbovat, ids, all, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusCreated {
		t.Fatalf("status %d", res.Status)
	}
	var got entries.MoveWriteResponse
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Toast != "Vânzare înregistrată · ♀ 12 561 · ♂ 794 · Hîrbovăț · ciclul închis" {
		t.Errorf("toast %q", got.Toast)
	}
	wantEffects := []entries.Effect{
		{Farm: "Hîrbovăț", Line: "Ciclu închis la Hîrbovăț, sapt. 59", Sub: "ferma ajunge la 0 păsări", Cycle: "close"},
	}
	if len(got.Effects) != 1 || got.Effects[0] != wantEffects[0] {
		t.Errorf("effects %+v", got.Effects)
	}
	if got.Alive == nil || *got.Alive != (httpx.SexPair[int]{}) {
		t.Errorf("alive %+v", got.Alive)
	}
	var end, endedBy string
	if err := d.App.QueryRow(t.Context(), `select c.end_date::text, c.ended_by::text from cycle c
		join series s on s.id = c.series_id where c.farm_id = $1 and s.name = 'Seria 2026'`, hirbovat).Scan(&end, &endedBy); err != nil {
		t.Fatal(err)
	}
	if end != "2026-11-18" || endedBy != "emptied" {
		t.Errorf("cycle end %q ended_by %q", end, endedBy)
	}
}

// T6 criterion 5 on the dev seed (S10 replay): the owner deletes the seeded
// 18.11 sale with a Motiv (DeleteEntry, T8); then H6.2 ♂ 98 is refused with the
// field and the banner of the board (Max 93), and H6.1 676 · 201 + H6.2 1 155 ·
// 88 is saved as 201 with the board's effects and Toast.
func TestSaleSeededReplay(t *testing.T) {
	d := testdb.NewSeeded(t)
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	ion := seededUser(t, d.App, "ion.rusu")
	owner := seededUser(t, d.App, "proprietar")
	ids := seededSectionIDs(t, d, hirbovat)

	var sale uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select id from entry where farm_id = $1 and kind = 'sale' and date = $2`,
		hirbovat, testdb.Today).Scan(&sale); err != nil {
		t.Fatalf("the seeded sale of 18.11: %v", err)
	}
	reason := "Vânzare dublată."
	if _, err := svc.DeleteEntry(t.Context(), owner, sale, entries.DeleteRequest{Reason: &reason}); err != nil {
		t.Fatal(err)
	}

	_, err := seededSale(t, svc, ion, hirbovat, ids, []saleCount{{"H6.2", 0, 98}}, false)
	status, body := seededErr(t, err)
	if status != http.StatusUnprocessableEntity || body.Code != httpx.CodeRefused ||
		body.Message != "Vânzare refuzată: Hîrbovăț › H6.2 ar ajunge la ♂ −5 pe 18.11.2026. Nicio secțiune nu poate scădea sub 0." {
		t.Fatalf("status %d body %+v", status, body)
	}
	if len(body.Refusals) != 1 || body.Refusals[0].Field != "rows[0].M" || body.Refusals[0].Max == nil || *body.Refusals[0].Max != 93 ||
		body.Refusals[0].Message != "H6.2: 98 depășește cei 93 cocoși în viață pe 18.11.2026. Introdu cel mult 93." {
		t.Errorf("refusals %+v", body.Refusals)
	}

	res, err := seededSale(t, svc, ion, hirbovat, ids, []saleCount{{"H6.1", 676, 201}, {"H6.2", 1155, 88}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusCreated {
		t.Fatalf("status %d", res.Status)
	}
	var got entries.MoveWriteResponse
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Toast != "Vânzare înregistrată · ♀ 1 831 · ♂ 289 · Hîrbovăț · ciclul continuă" {
		t.Errorf("toast %q", got.Toast)
	}
	wantEffect := entries.Effect{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 59", Sub: "rămân ♀ 12 561 · ♂ 794", Cycle: "continue"}
	if len(got.Effects) != 1 || got.Effects[0] != wantEffect {
		t.Errorf("effects %+v", got.Effects)
	}
	if got.Alive == nil || *got.Alive != (httpx.SexPair[int]{F: 12561, M: 794}) {
		t.Errorf("alive %+v", got.Alive)
	}
}
