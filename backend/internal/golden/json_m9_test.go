package golden_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/golden"
)

// The M9 JSON golden files (plan M9-D11): the Cântărire form and entry read,
// Introdus azi, Istoric, the Producție report and its table, on the dev seed
// as of 18.11.2026 12:00. A test of its own so that -update rewrites only
// them (the home and farms files are rewritten by their own tests):
//
//	go test ./internal/golden -run 'TestJSONGoldenM9$' -update

// telitaManager is the Telița-only manager of the no-laying file.
func (b *board) telitaManager() auth.Principal {
	return auth.Principal{Name: "Ion Rusu", Role: auth.Manager, FarmIDs: []uuid.UUID{b.telita}}
}

// weighingEntryID is the seeded 10.11.2026 H5.1 ♀ weighing of Hîrbovăț.
func (b *board) weighingEntryID(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := b.d.App.QueryRow(t.Context(), `select w.entry_id from weighing w join section s on s.id = w.section_id
		where s.code = 'H5.1' and w.date = '2026-11-10' and w.sex = 'F' and w.farm_id = $1`, b.hirbovat).Scan(&id); err != nil {
		t.Fatalf("the 10.11 weighing: %v", err)
	}
	return id
}

func TestJSONGoldenM9(t *testing.T) {
	b := newBoard(t)
	manager := seededPrincipal(t, b.d.App, "ion.rusu")
	vetP := seededPrincipal(t, b.d.App, "dr.ceban")
	h1 := b.sectionOf(t, "telita", "H1").String()
	h51 := b.sectionOf(t, "hirbovat", "H5.1").String()
	hid, tid := b.hirbovat.String(), b.telita.String()
	corrected := correctedEntry(t, b.d.App).String()
	prod := "/api/reports/production?farmId="
	cases := []struct {
		file string
		p    auth.Principal
		path string
	}{
		{"forms/weighing_telita_h1_20260224_owner.json", b.owner, "/api/forms/weighing?farmId=" + tid + "&date=2026-02-24&sectionId=" + h1},
		{"forms/weighing_hirbovat_h51_vet.json", vetP, "/api/forms/weighing?farmId=" + hid + "&sectionId=" + h51 + "&sex=F"},
		{"entries/entry_weighing_h51f.json", b.owner, "/api/entries/" + b.weighingEntryID(t).String()},
		{"entries/today_vet.json", vetP, "/api/entries/today"},
		{"entries/today_manager.json", manager, "/api/entries/today"},
		{"entries/today_owner_empty.json", b.owner, "/api/entries/today"},
		{"history/audit_owner_default.json", b.owner, "/api/audit"},
		{"history/audit_manager_default.json", manager, "/api/audit"},
		{"history/audit_owner_entry.json", b.owner, "/api/audit?entryId=" + corrected},
		{"reports/production_hirbovat_owner.json", b.owner, prod + hid},
		{"reports/production_hirbovat_viewer.json", b.viewer, prod + hid},
		{"reports/production_hirbovat_seria2025.json", b.owner, prod + hid + "&cycleId=" + cycleID(t, b.d.App, b.hirbovat, "Seria 2025").String()},
		{"reports/production_telita_manager_nolaying.json", b.telitaManager(), "/api/reports/production"},
	}
	tokens := idTokens(t, t.Context(), b.d.App)
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			c := b.do(t, tc.p, http.MethodGet, tc.path, "")
			got := normaliseWrites(t, normalise(t, json.RawMessage(m7OK(t, c, http.StatusOK)), tokens))
			compareGolden(t, tc.file, got)
		})
	}

	// The Producție table (S14): newest 4 weeks, and the whole cycle by week.
	f := newFixture(t)
	for _, tc := range []struct{ file, query string }{
		{"table_report_production_weeks4.json", "view=report-production&farmId=" + hid + "&period=weeks:4"},
		{"table_report_production_cycle_week.json", "view=report-production&farmId=" + hid + "&period=cycle&grain=week"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			res := f.table(t, tc.query)
			if p := nullContainers(res); len(p) > 0 {
				t.Errorf("null lists at %q", p)
			}
			compareGolden(t, filepath.Join("periodtable", tc.file), normalise(t, res, f.tokens))
		})
	}
}

// TestM9FiguresMatchGoldens: the figures the M9 routes recompute are golden
// 23's and golden 32's: the Producție "Vârf de ouat" stat is SAPT 30 at
// 90,3 % (golden 23's PeakLay), and calc.CompareWeight on Telița H1 of
// 24.02.2026 is the Greutate row of golden 32 (+7,7 %, abatere).
func TestM9FiguresMatchGoldens(t *testing.T) {
	env := golden.Env{DB: newFixture(t).db}
	rows := map[int]golden.Row{}
	for _, r := range golden.Rows() {
		rows[r.ID] = r
	}

	g23, err := rows[23].Got(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	peak, err := golden.ProductionPeak(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	if want := g23.(golden.PeakLay); peak.Sapt != want.Sapt || peak.Lay != want.Lay {
		t.Errorf("Producție peakLay stat = SAPT %d %s %%, golden 23 = SAPT %d %s %%", peak.Sapt, peak.Lay, want.Sapt, want.Lay)
	}

	g32, err := rows[32].Got(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	cmp, err := golden.CompareTelitaWeighing(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	if want := g32.(golden.Weighing); cmp != want {
		t.Errorf("CompareWeight on Telița H1 24.02 = %+v, golden 32 = %+v", cmp, want)
	}
}
