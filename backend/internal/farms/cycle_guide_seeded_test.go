package farms_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// setGuide is a PATCH of the cycle's guide to guide (nil: none) by the owner.
func setGuide(t *testing.T, d *testdb.DB, owner auth.Principal, cycle uuid.UUID, guide *uuid.UUID) (farms.GuideChangeResponse, error) {
	t.Helper()
	req := farms.GuideChangeRequest{GuideID: httpx.Optional[uuid.UUID]{Set: true, Null: guide == nil}}
	if guide != nil {
		req.GuideID.V = *guide
	}
	return farms.NewService(db.NewStore(d.App), d.Clock).ChangeGuide(t.Context(), owner, cycle, req)
}

// wantRefusal checks err is the envelope error status, code and message.
func wantRefusal(t *testing.T, err error, status int, code, msg string) {
	t.Helper()
	var he httpx.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("error %v, want %d %s", err, status, code)
	}
	gotStatus, body := he.HTTPError()
	if gotStatus != status || body.Code != code || body.Message != msg {
		t.Fatalf("error %d %s %q, want %d %s %q", gotStatus, body.Code, body.Message, status, code, msg)
	}
}

// seededGuideCase looks up the owner, Hîrbovăț's open cycle and the guide
// "Ross 308 ouat" of the dev seed.
func seededGuideCase(t *testing.T, d *testdb.DB) (owner auth.Principal, open uuid.UUID, ouat uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	if err := d.App.QueryRow(ctx, `select id, name from app_user where role = 'owner' order by login limit 1`).
		Scan(&owner.UserID, &owner.Name); err != nil {
		t.Fatal(err)
	}
	owner.Role = auth.Owner
	if err := d.App.QueryRow(ctx, `select c.id from cycle c join farm f on f.id = c.farm_id
		where f.name_key = 'hirbovat' and c.end_date is null`).Scan(&open); err != nil {
		t.Fatal(err)
	}
	if err := d.App.QueryRow(ctx, `select id from guide where name = 'Ross 308 ouat'`).Scan(&ouat); err != nil {
		t.Fatal(err)
	}
	return owner, open, ouat
}

// TestGuideChangeSeeded runs §11.8-style guide changes on the dev seed:
// Hîrbovăț's open cycle without a guide and back, the closed cycle of
// Telița, the closed series of Hîrbovăț and a guide of the other type.
func TestGuideChangeSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	owner, open, ouat := seededGuideCase(t, d)
	hirbovat, _ := seria2025(t, d.App) // the farm of Seria 2025

	res, err := setGuide(t, d, owner, open, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cycle.ID != open || res.Cycle.Guide != nil {
		t.Fatalf("cycle %+v, want the open cycle with no guide", res.Cycle)
	}
	if want := "Ghid schimbat · Hîrbovăț · Seria 2026 · fără ghid"; res.Toast != want {
		t.Errorf("toast %q, want %q", res.Toast, want)
	}

	// The farm summary now reads no guide for the open cycle.
	summary, err := farms.BuildSummary(ctx, d.App, farms.Input{
		Principal: owner, FarmID: hirbovat, Today: testdb.Today, Now: testdb.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Readout == nil {
		t.Fatal("no readout on the seed")
	}
	if summary.Readout.Guide != nil || !strings.HasSuffix(summary.Readout.Label, "ghid – fără ghid") {
		t.Errorf("readout %q guide %v, want no guide", summary.Readout.Label, summary.Readout.Guide)
	}

	// Back to "Ross 308 ouat".
	res, err = setGuide(t, d, owner, open, &ouat)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cycle.Guide == nil || res.Cycle.Guide.ID != ouat {
		t.Fatalf("guide %+v, want Ross 308 ouat", res.Cycle.Guide)
	}
	if want := "Ghid schimbat · Hîrbovăț · Seria 2026 · Ross 308 ouat"; res.Toast != want {
		t.Errorf("toast %q, want %q", res.Toast, want)
	}

	// Telița's closed cycle (its series is still active): 422.
	var telitaClosed uuid.UUID
	if err := d.App.QueryRow(ctx, `select c.id from cycle c join farm f on f.id = c.farm_id
		where f.name_key = 'telita' and c.end_date is not null`).Scan(&telitaClosed); err != nil {
		t.Fatal(err)
	}
	_, err = setGuide(t, d, owner, telitaClosed, nil)
	wantRefusal(t, err, 422, "REFUSED", "Ghidul se schimbă doar pentru ciclul deschis.")

	// Hîrbovăț's Seria 2025 cycle (closed series): 409.
	_, legacy := seria2025(t, d.App)
	_, err = setGuide(t, d, owner, legacy.ID, nil)
	wantRefusal(t, err, 409, "SERIES_CLOSED", "Seria 2025 e închisă: nu mai primește înregistrări sau corecții.")

	// A growth guide on the laying farm: C5 refusal, nothing written.
	var growth uuid.UUID
	if err := d.App.QueryRow(ctx, `select id from guide where name = 'Ross 308 creștere'`).Scan(&growth); err != nil {
		t.Fatal(err)
	}
	_, err = setGuide(t, d, owner, open, &growth)
	wantRefusal(t, err, 422, "REFUSED",
		"Ghidul „Ross 308 creștere” este pentru creștere. Ferma Hîrbovăț este de ouat. Alege un ghid de ouat sau schimbă tipul.")
	var guide uuid.UUID
	if err := d.App.QueryRow(ctx, `select guide_id from cycle where id = $1`, open).Scan(&guide); err != nil {
		t.Fatal(err)
	}
	if guide != ouat {
		t.Errorf("a refused change moved the guide to %s", guide)
	}
}
