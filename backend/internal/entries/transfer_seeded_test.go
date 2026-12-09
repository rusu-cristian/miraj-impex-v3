package entries_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// T5 criterion 5 on the dev seed (the S9 ciclu-nou figures): on 18.11.2026
// Ion Rusu moves ♀ 475 · ♂ 5 from Hîrbovăț H6.2 to the empty Telița H1. The
// dry run and the save both give the board's effects and sections, and the
// cycle the move opens in Telița copies the farm's guide (verify item 3).
func TestTransferCiclulNouSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	telita := seededFarm(t, d.App, "telita")
	ion := seededUser(t, d.App, "ion.rusu")
	count := func(n int64) *num.Num { x := num.FromInt(n); return &x }
	section := func(farm uuid.UUID, code string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := d.App.QueryRow(ctx, `select id from section where farm_id = $1 and code = $2`, farm, code).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	req := func(key *uuid.UUID, dry bool) entries.TransferCreateRequest {
		return entries.TransferCreateRequest{
			WriteMeta: httpx.WriteMeta{ClientRequestID: key, DryRun: dry},
			TransferValues: entries.TransferValues{
				Date: testdb.Today, FromSectionID: section(hirbovat, "H6.2"), ToSectionID: section(telita, "H1"),
				F: count(475), M: count(5),
			},
		}
	}
	wantEffects := []entries.Effect{
		{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 59", Sub: "rămân ♀ 12 086 · ♂ 789", Cycle: "continue"},
		{Farm: "Telița", Line: "Ciclu nou la Telița, sapt. 59", Sub: "ferma e goală", Cycle: "open"},
	}
	wantSections := []entries.MoveSection{
		{Code: "H6.2", Farm: "Hîrbovăț", Before: httpx.SexPair[int]{F: 475, M: 5}, After: httpx.SexPair[int]{F: 0, M: 0}},
		{Code: "H1", Farm: "Telița", Before: httpx.SexPair[int]{F: 0, M: 0}, After: httpx.SexPair[int]{F: 475, M: 5}},
	}

	dry, err := svc.CreateTransfer(ctx, ion, req(nil, true))
	var dryBody entries.MoveDryRun
	if err := json.Unmarshal(dry.Body, &dryBody); err != nil {
		t.Fatal(err)
	}
	if err != nil || dry.Status != http.StatusOK || !slices.Equal(dryBody.Effects, wantEffects) || !slices.Equal(dryBody.Sections, wantSections) {
		t.Errorf("dry run: %d %v %s", dry.Status, err, dry.Body)
	}

	key := uuid.New()
	res, err := svc.CreateTransfer(ctx, ion, req(&key, false))
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("save: %d %v %s", res.Status, err, res.Body)
	}
	var resp entries.MoveWriteResponse
	if err := json.Unmarshal(res.Body, &resp); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resp.Effects, wantEffects) || !slices.Equal(resp.Sections, wantSections) ||
		resp.Toast != "Transfer salvat · ♀ 475 · ♂ 5 · Hîrbovăț H6.2 → Telița H1 · ciclu nou la Telița" {
		t.Errorf("save: %s", res.Body)
	}

	var (
		started, guide, farmGuide string
	)
	if err := d.App.QueryRow(ctx, `select c.started_by::text, coalesce(c.guide_id::text, ''), coalesce(f.guide_id::text, '')
		from cycle c join farm f on f.id = c.farm_id
		where c.farm_id = $1 and c.start_date = $2 and c.end_date is null`, telita, testdb.Today).Scan(&started, &guide, &farmGuide); err != nil {
		t.Fatal(err)
	}
	if started != "auto" || farmGuide == "" || guide != farmGuide {
		t.Errorf("the new Telița cycle: started_by %q, guide %q, want the farm's guide %q", started, guide, farmGuide)
	}
}
