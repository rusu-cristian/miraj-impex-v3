package entries_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// T10 criterion 6 on the dev seed: the owner corrects the 18.11 sale's H6.2 ♂
// from 88 to 95 with a Motiv: 422 with the M5 removal form "H6.2 ♂ 95: ar lăsa
// −2 cocoși azi, 18.11.2026. Scrie cel mult 93." and Max 93; nothing is written.
func TestSaleUpdateSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	ids := seededSectionIDs(t, d, hirbovat)
	id := seededSaleOf(t, d, hirbovat)
	var owner auth.Principal
	if err := d.App.QueryRow(ctx, `select id, name from app_user where role = 'owner' order by created_at limit 1`).
		Scan(&owner.UserID, &owner.Name); err != nil {
		t.Fatal(err)
	}
	owner.Role = auth.Owner

	s, err := entries.LoadStored(ctx, d.App, id, dbq.EntryKindSale, hirbovat, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	v := s.Sale()
	pos := -1
	for i, row := range v.Rows {
		if row.SectionID == ids["H6.2"] {
			n := num.FromInt(95)
			v.Rows[i].M = &n
			pos = i
		}
	}
	if pos < 0 {
		t.Fatal("the seeded sale has no H6.2 row")
	}
	var at time.Time
	if err := d.App.QueryRow(ctx, `select coalesce(updated_at, created_at) from entry where id = $1`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	reason := "Numărare greșită."
	_, err = svc.UpdateSale(ctx, owner, id, entries.SaleUpdateRequest{
		IfVersion: at.UTC().Format("2006-01-02T15:04:05.000000Z07:00"), Values: v, Reason: &reason,
	})
	status, body := seededErr(t, err)
	wantField := "values.rows[" + strconv.Itoa(pos) + "].M"
	if status != http.StatusUnprocessableEntity || len(body.Refusals) != 1 ||
		body.Refusals[0].Message != "H6.2 ♂ 95: ar lăsa −2 cocoși azi, 18.11.2026. Scrie cel mult 93." ||
		body.Refusals[0].Field != wantField || body.Refusals[0].Max == nil || *body.Refusals[0].Max != 93 {
		t.Errorf("refusal %d %+v", status, body)
	}
	if !strings.HasPrefix(body.Message, "Corecția ar lăsa H6.2 cu −2 cocoși azi, 18.11.2026.") {
		t.Errorf("banner = %q", body.Message)
	}
	var stillTotal int
	if err := d.App.QueryRow(ctx, `select -coalesce(sum(qty), 0) from bird_event where entry_id = $1 and section_id = $2 and sex = 'M' and deleted_at is null`,
		id, ids["H6.2"]).Scan(&stillTotal); err != nil || stillTotal != 88 {
		t.Errorf("H6.2 ♂ of the seeded sale = %d, %v; the refused correction must keep 88", stillTotal, err)
	}
}
