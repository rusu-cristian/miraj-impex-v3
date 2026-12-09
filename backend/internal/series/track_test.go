package series_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/series"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

func TestBuildTrackSeeded(t *testing.T) {
	s := newSeeded(t)
	build := func(p auth.Principal) series.HomeTrack {
		t.Helper()
		res, err := series.BuildTrack(t.Context(), s.d.App, series.Input{Principal: p, SeriesID: s.s26, Today: testdb.Today, Now: testdb.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	owner := build(auth.Principal{UserID: uuid.New(), Role: auth.Owner})
	if len(owner.Lanes) != 2 {
		t.Fatalf("owner lanes = %d, want 2", len(owner.Lanes))
	}
	names := map[string]bool{owner.Lanes[0].Farm.Name: true, owner.Lanes[1].Farm.Name: true}
	if !names["Telița"] || !names["Hîrbovăț"] {
		t.Errorf("owner lanes = %v, want Telița and Hîrbovăț", names)
	}
	if owner.SaptToday == nil || *owner.SaptToday != 59 || owner.Series.Name != "Seria 2026" || owner.Series.ID != s.s26 {
		t.Errorf("owner series = %+v saptToday = %v, want Seria 2026, 59", owner.Series, owner.SaptToday)
	}
	viewer := build(auth.Principal{UserID: uuid.New(), Role: auth.Viewer, FarmIDs: []uuid.UUID{s.hirbovat}})
	if len(viewer.Lanes) != 1 || viewer.Lanes[0].Farm.ID != s.hirbovat {
		t.Errorf("viewer lanes = %+v, want Hîrbovăț only", viewer.Lanes)
	}
	_, err := series.BuildTrack(t.Context(), s.d.App, series.Input{
		Principal: auth.Principal{UserID: uuid.New(), Role: auth.Viewer}, SeriesID: s.s26, Today: testdb.Today, Now: testdb.Now(),
	})
	if err != series.ErrSeriesNotFound {
		t.Errorf("no farms: err = %v, want ErrSeriesNotFound", err)
	}
}
