package golden_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/golden"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/home"
)

// The M8 JSON golden files of GET /api/home (plan M8-D9), under
// testdata/home/: one per role plus the empty states, on the dev seed as of
// 18.11.2026 12:00 (and 10:40 for the manager's before-noon file). A test of
// its own so that -update rewrites only them:
//
//	go test ./internal/golden -run 'TestJSONGoldenM8Home$' -update

// vet is a vet with access to farms.
func vet(farms ...uuid.UUID) auth.Principal {
	return auth.Principal{Name: "Dr. Ceban", Role: auth.Vet, FarmIDs: farms}
}

func TestJSONGoldenM8Home(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	before := time.Date(2026, time.November, 18, 10, 40, 0, 0, golden.Now.Location())
	// M9-D11: the vet and manager files are the seeded users', so that their
	// Introdus azi block (`today`) has the saves of 18.11.
	seededVet, seededManager := seededPrincipal(t, f.db, "dr.ceban"), seededPrincipal(t, f.db, "ion.rusu")
	telitaManager := auth.Principal{Name: "Ion Rusu", Role: auth.Manager, FarmIDs: []uuid.UUID{f.telita}}
	cases := []struct {
		file string
		p    auth.Principal
		now  time.Time
	}{
		{"home_owner.json", owner, golden.Now},
		{"home_manager.json", seededManager, golden.Now},
		{"home_vet.json", seededVet, golden.Now},
		{"home_viewer.json", f.viewer(), golden.Now},
		{"home_vet_telita.json", vet(f.telita), golden.Now},
		{"home_manager_telita.json", telitaManager, golden.Now},
		{"home_nofarm.json", vet(), golden.Now},
		{"home_manager_1040.json", seededManager, before},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			res, err := home.Build(ctx, f.db, home.Input{Principal: tc.p, Today: golden.AsOf, Now: tc.now})
			if err != nil {
				t.Fatal(err)
			}
			compareGolden(t, filepath.Join("home", tc.file), normalise(t, res, f.tokens))
		})
	}
}
