package entries_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// seededSectionOf is a form's section as the test compares it: code, hall
// and the counts at the end of the day.
type seededSectionOf struct {
	code, hall string
	f, m       int
}

func seededSections(s []entries.MoveFormSection) []seededSectionOf {
	out := []seededSectionOf{}
	for _, x := range s {
		out = append(out, seededSectionOf{x.Code, x.HallCode, x.Alive.F, x.Alive.M})
	}
	return out
}

// T7 criterion 2 on the dev seed: the Vânzare form of Hîrbovăț on 18.11 after
// the seeded sale of 18.11 (the S10 hint and the end-of-day counts), and on
// 17.11, which is the start of 18.11 (♀ 14 395 · ♂ 1 083, the S10 figures
// before the sale).
func TestSaleFormSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	ion := seededUser(t, d.App, "ion.rusu")

	res, err := svc.SaleForm(ctx, ion, hirbovat, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary != "ouat · 6 secțiuni · 4 cu păsări · în viață ♀ 12\u202f561 · ♂ 794" || res.SAPT == nil || *res.SAPT != 59 ||
		res.Cycle == nil || res.Cycle.Series != "Seria 2026" || res.Cycle.StartDate.String() != "2026-02-22" ||
		res.Empty != nil || res.LockedReason != nil || res.Alive != (httpx.SexPair[int]{F: 12561, M: 794}) {
		t.Errorf("18.11: summary %q, sapt %v, cycle %+v, empty %+v, locked %v, alive %+v",
			res.Summary, res.SAPT, res.Cycle, res.Empty, res.LockedReason, res.Alive)
	}
	want := []seededSectionOf{
		{"H5.1", "H5", 4263, 342}, {"H5.2", "H5", 4281, 323}, {"H6.1", "H6", 3542, 124}, {"H6.2", "H6", 475, 5},
	}
	if got := seededSections(res.Sections); !slices.Equal(got, want) {
		t.Errorf("18.11 sections = %+v,\nwant %+v", got, want)
	}
	wantHalls := []entries.FormEmptyHall{{Hall: "H7", EmptySince: timex.MustDay(2026, time.November, 14), Label: "goală din 14.11.2026 · H7.1, H7.2"}}
	if !slices.Equal(res.EmptyHalls, wantHalls) {
		t.Errorf("emptyHalls = %+v, want %+v", res.EmptyHalls, wantHalls)
	}

	before, err := svc.SaleForm(ctx, ion, hirbovat, timex.MustDay(2026, time.November, 17))
	if err != nil {
		t.Fatal(err)
	}
	if before.Alive != (httpx.SexPair[int]{F: 14395, M: 1083}) {
		t.Errorf("17.11 alive = %+v, want ♀ 14 395 · ♂ 1 083", before.Alive)
	}
	wantBefore := []seededSectionOf{
		{"H5.1", "H5", 4264, 342}, {"H5.2", "H5", 4283, 323}, {"H6.1", "H6", 4218, 325}, {"H6.2", "H6", 1630, 93},
	}
	if got := seededSections(before.Sections); !slices.Equal(got, wantBefore) {
		t.Errorf("17.11 sections = %+v,\nwant %+v", got, wantBefore)
	}
}

// T7 criterion 2 on the dev seed: the Transfer form for the owner on 18.11
// has both farms. Hîrbovăț has its cycle and six sections (H7.1 and H7.2
// empty). Telița has no cycle, its empty state and six empty sections.
func TestTransferFormSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	owner := seededOwner(t, d.App)

	res, err := svc.TransferForm(ctx, owner, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Farms) != 2 || res.Farms[0].Farm.Name != "Hîrbovăț" || res.Farms[1].Farm.Name != "Telița" {
		t.Fatalf("farms = %+v", res.Farms)
	}
	h := res.Farms[0]
	if h.Cycle == nil || h.Cycle.Series != "Seria 2026" || h.Cycle.SAPT != 59 || h.Cycle.StartDate.String() != "2026-02-22" ||
		h.Empty != nil || h.LockedReason != nil || h.Alive != (httpx.SexPair[int]{F: 12561, M: 794}) {
		t.Errorf("Hîrbovăț: cycle %+v, empty %+v, alive %+v", h.Cycle, h.Empty, h.Alive)
	}
	wantH := []seededSectionOf{
		{"H5.1", "H5", 4263, 342}, {"H5.2", "H5", 4281, 323}, {"H6.1", "H6", 3542, 124},
		{"H6.2", "H6", 475, 5}, {"H7.1", "H7", 0, 0}, {"H7.2", "H7", 0, 0},
	}
	if got := seededSections(h.Sections); !slices.Equal(got, wantH) {
		t.Errorf("Hîrbovăț sections = %+v,\nwant %+v", got, wantH)
	}

	te := res.Farms[1]
	if te.Cycle != nil || te.Empty == nil || te.Empty.Since == nil || te.Empty.Since.String() != "2026-02-28" ||
		te.Empty.Label != "Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21." ||
		te.Alive != (httpx.SexPair[int]{}) || len(te.Sections) != 6 {
		t.Errorf("Telița: cycle %+v, empty %+v, alive %+v, %d sections", te.Cycle, te.Empty, te.Alive, len(te.Sections))
	}
	for _, s := range te.Sections {
		if s.Alive != (httpx.SexPair[int]{}) {
			t.Errorf("Telița section %s = %+v, want 0 · 0", s.Code, s.Alive)
		}
	}

	// Ion Rusu sees both farms too; a closed series locks its days (Seria 2025).
	ionRes, err := svc.TransferForm(ctx, seededUser(t, d.App, "ion.rusu"), testdb.Today)
	if err != nil || len(ionRes.Farms) != 2 {
		t.Errorf("manager: %d farms, %v", len(ionRes.Farms), err)
	}
	closed, err := svc.SaleForm(ctx, seededUser(t, d.App, "ion.rusu"), seededFarm(t, d.App, "hirbovat"), timex.MustDay(2025, time.April, 1))
	if err != nil {
		t.Fatal(err)
	}
	if closed.Cycle == nil || closed.Cycle.Series != "Seria 2025" || closed.LockedReason == nil ||
		*closed.LockedReason != messages.SeriesClosed("Seria 2025") {
		t.Errorf("Hîrbovăț 1.04.2025: cycle %+v, lockedReason %v", closed.Cycle, closed.LockedReason)
	}
}

// T7 criterion 2 on the dev seed (access): the vet and the viewer get 403
// FORBIDDEN on both forms.
func TestMoveFormsSeededForbidden(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	hirbovat := seededFarm(t, d.App, "hirbovat")
	for _, login := range []string{"dr.ceban", "observator"} {
		p := seededUser(t, d.App, login)
		_, err := svc.TransferForm(ctx, p, testdb.Today)
		if status := seededStatus(t, err); status != http.StatusForbidden {
			t.Errorf("%s transfer form: status %d, want 403", login, status)
		}
		_, err = svc.SaleForm(ctx, p, hirbovat, testdb.Today)
		if status := seededStatus(t, err); status != http.StatusForbidden {
			t.Errorf("%s sale form: status %d, want 403", login, status)
		}
	}
	// An owner's unknown farm is 404.
	_, err := svc.SaleForm(ctx, seededOwner(t, d.App), uuid.New(), testdb.Today)
	if status := seededStatus(t, err); status != http.StatusNotFound {
		t.Errorf("owner, unknown farm: status %d, want 404", status)
	}
}

// seededStatus is the HTTP status of a service error (0 for no error).
func seededStatus(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	var he *httpx.Error
	if !errors.As(err, &he) {
		t.Fatalf("not an envelope error: %v", err)
	}
	return he.Status
}

// seededOwner is the seeded owner's principal (every farm).
func seededOwner(t *testing.T, d dbq.DBTX) auth.Principal {
	t.Helper()
	return seededUser(t, d, "proprietar")
}
