package entries_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// weighingEnv is a fresh seeded database with the entries routes mounted.
type weighingEnv struct {
	t   *testing.T
	d   *testdb.DB
	mux *http.ServeMux
}

func newWeighingEnv(t *testing.T) weighingEnv {
	t.Helper()
	d := testdb.NewSeeded(t)
	mux := http.NewServeMux()
	entries.NewHandler(entries.NewService(db.NewStore(d.App), d.Clock)).Routes(mux, httpx.NewChain())
	return weighingEnv{t: t, d: d, mux: mux}
}

func (e weighingEnv) section(farm uuid.UUID, code string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.d.App.QueryRow(e.t.Context(), `select id from section where farm_id = $1 and code = $2`, farm, code).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e weighingEnv) do(p auth.Principal, method, path string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequestWithContext(auth.WithPrincipal(e.t.Context(), p), method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, req)
	return w
}

// post is a weighing save with a fresh clientRequestId; extra keys override.
func (e weighingEnv) post(p auth.Principal, farm, section uuid.UUID, day timex.Day, sex string, extra map[string]any) *httptest.ResponseRecorder {
	e.t.Helper()
	body := map[string]any{"farmId": farm, "date": day, "sectionId": section, "sex": sex, "clientRequestId": uuid.New()}
	for k, v := range extra {
		body[k] = v
	}
	return e.do(p, http.MethodPost, "/api/entries/weighing", body)
}

func (e weighingEnv) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.d.App.QueryRow(e.t.Context(), q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func wantBody(t *testing.T, w *httptest.ResponseRecorder, status int, subs ...string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d %s, want %d", w.Code, w.Body, status)
	}
	for _, s := range subs {
		if !strings.Contains(w.Body.String(), s) {
			t.Errorf("body lacks %s:\n%s", s, w.Body)
		}
	}
}

// T6 criterion 3: the vet's weighing of Hîrbovăț H5.1 ♀ today (no guide row
// for SAPT 57): 201, toast, no comparison figures, one audit row, one
// entry.created, then the replay answers the same bytes.
func TestCreateWeighingSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	farm := seededFarm(t, e.d.App, "hirbovat")
	vet := seededUser(t, e.d.App, "dr.ceban")
	h51 := e.section(farm, "H5.1")
	key := uuid.New()
	extra := map[string]any{"avgWeightG": 4010, "cvPct": 7.9, "uniformityPct": 81, "sampleSize": 60, "clientRequestId": key}

	first := e.post(vet, farm, h51, testdb.Today, "F", extra)
	wantBody(t, first, http.StatusCreated,
		"\"toast\":\"Cântărire salvată · H5.1 ♀ 4\u202f010 g\"", `"guideG":null`, `"diffPct":null`, `"status":null`, `"warnings":[]`)
	var resp entries.WeighingResponse
	if err := json.Unmarshal(first.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Entry.Kind != string(dbq.EntryKindWeighing) {
		t.Errorf("kind = %s", resp.Entry.Kind)
	}
	var action, summary string
	var types []string
	if n := e.count(`select count(*) from audit_log where entry_id = $1`, resp.Entry.ID); n != 1 {
		t.Errorf("audit rows = %d, want 1", n)
	}
	if err := e.d.App.QueryRow(t.Context(), `select action::text, summary, record_types::text[] from audit_log where entry_id = $1`,
		resp.Entry.ID).Scan(&action, &summary, &types); err != nil {
		t.Fatal(err)
	}
	if action != "create" || summary != "Cântărire · H5.1" || len(types) != 1 || types[0] != "cantarire" {
		t.Errorf("audit = %s %q %v", action, summary, types)
	}
	if n := e.count(`select count(*) from live_event where type = 'entry.created' and payload->>'entryId' = $1::text`, resp.Entry.ID); n != 1 {
		t.Errorf("entry.created events = %d, want 1", n)
	}
	if n := e.count(`select count(*) from weighing where entry_id = $1 and avg_weight_g = 4010 and cv_pct = 7.9
		and uniformity_pct = 81 and sample_size = 60`, resp.Entry.ID); n != 1 {
		t.Errorf("weighing rows = %d, want 1", n)
	}
	if again := e.post(vet, farm, h51, testdb.Today, "F", extra); again.Code != http.StatusOK || !bytes.Equal(again.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("replay = %d %s, want 200 with the first bytes", again.Code, again.Body)
	}
	if n := e.count(`select count(*) from weighing where section_id = $1 and date = $2 and deleted_at is null`, h51, testdb.Today); n != 1 {
		t.Errorf("live weighings after the replay = %d, want 1", n)
	}
	// The key is now held: a new save is W5.
	wantBody(t, e.post(vet, farm, h51, testdb.Today, "F", map[string]any{"avgWeightG": 4000}),
		http.StatusConflict, `"code":"ALREADY_ENTERED"`, resp.Entry.ID.String())
	// The save shows in the farm's Jurnal as a weighing row with H5.1's mean.
	now := e.d.Clock.Now()
	jr, err := farms.BuildJournal(t.Context(), e.d.App, farms.JournalInput{
		Principal: vet, FarmID: farm, Limit: 50, Today: testdb.Today, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range jr.Rows {
		if r.EntryID != nil && *r.EntryID == resp.Entry.ID {
			found = r.Kind == string(dbq.EntryKindWeighing) && r.Summary == "Cântărire · H5.1" && r.Date == testdb.Today
		}
	}
	if !found {
		t.Errorf("the new weighing is not in the Jurnal: %+v", jr.Rows)
	}
}

// Level 1 (W2, W3, A13) and the 400s that come before the transaction.
func TestCreateWeighingLevel1Seeded(t *testing.T) {
	e := newWeighingEnv(t)
	farm := seededFarm(t, e.d.App, "hirbovat")
	vet := seededUser(t, e.d.App, "dr.ceban")
	h51 := e.section(farm, "H5.1")
	for _, tc := range []struct {
		name  string
		extra map[string]any
		want  []string
	}{
		{"weight zero", map[string]any{"avgWeightG": 0}, []string{"Scrie masa medie în grame.", `"path":"avgWeightG"`}},
		{"weight too high", map[string]any{"avgWeightG": 10001}, []string{"Scrie masa medie în grame."}},
		{"weight missing", map[string]any{}, []string{"Scrie masa medie în grame."}},
		{"weight 2 decimals", map[string]any{"avgWeightG": 4010.55}, []string{`"path":"avgWeightG"`}},
		{"uniformity 790", map[string]any{"avgWeightG": 4010, "uniformityPct": 790},
			[]string{"H5.1 ♀: uniformitate 790% e peste limită. Scrie o valoare între 0 și 100%."}},
		{"sample 0", map[string]any{"avgWeightG": 4010, "sampleSize": 0}, []string{"Mărimea probei e cel puțin 1 pasăre."}},
		{"sample 1.5", map[string]any{"avgWeightG": 4010, "sampleSize": 1.5}, []string{`"path":"sampleSize"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantBody(t, e.post(vet, farm, h51, testdb.Today, "F", tc.extra), http.StatusBadRequest, tc.want...)
		})
	}
	t.Run("sex", func(t *testing.T) {
		wantBody(t, e.post(vet, farm, h51, testdb.Today, "X", map[string]any{"avgWeightG": 4010}), http.StatusBadRequest, `"path":"sex"`)
	})
	t.Run("non-leaf section", func(t *testing.T) {
		var hall uuid.UUID
		if err := e.d.App.QueryRow(t.Context(), `select p.id from section p where p.farm_id = $1 and exists
			(select 1 from section c where c.parent_id = p.id) limit 1`, farm).Scan(&hall); err != nil {
			t.Skip("no parent section in the seed")
		}
		wantBody(t, e.post(vet, farm, hall, testdb.Today, "F", map[string]any{"avgWeightG": 4010}), http.StatusBadRequest, `"path":"sectionId"`)
	})
	if n := e.count(`select count(*) from weighing where section_id = $1 and date = $2`, h51, testdb.Today); n != 0 {
		t.Errorf("rejected saves wrote %d rows", n)
	}
}

// W1, W4 and the level-2 refusals on Telița's 24.02.2026 (SAPT 21, guide of
// week 20 = 2 370 g for the hens, tolerance 5%).
func TestCreateWeighingRulesSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	owner := seededUser(t, e.d.App, "ion.rusu")
	telita := seededFarm(t, e.d.App, "telita")
	h1 := e.section(telita, "H1")
	day := timex.MustDay(2026, time.February, 24)

	// W1: H1 holds hens only.
	wantBody(t, e.post(owner, telita, h1, day, "M", map[string]any{"avgWeightG": 3000}), http.StatusUnprocessableEntity,
		"H1 nu are cocoși pe 24.02.2026.")
	// A future day is refused for every role.
	wantBody(t, e.post(owner, telita, h1, testdb.Today.AddDays(1), "F", map[string]any{"avgWeightG": 3000}), http.StatusUnprocessableEntity,
		"19.11.2026 e în viitor")

	// W5 against the imported row, then W4 once it is gone.
	wantBody(t, e.post(owner, telita, h1, day, "F", map[string]any{"avgWeightG": 2553}), http.StatusConflict, `"code":"ALREADY_ENTERED"`)
	if _, err := e.d.App.Exec(t.Context(), `update weighing set deleted_at = $3 where section_id = $1 and date = $2 and sex = 'F'`,
		h1, day, testdb.Now()); err != nil {
		t.Fatal(err)
	}
	// Dry run first: nothing is written.
	wantBody(t, e.post(owner, telita, h1, day, "F", map[string]any{"avgWeightG": 2553, "dryRun": true}), http.StatusOK,
		`"effects":[]`, `"code":"WEIGHT_GUIDE"`, `"refusals":[]`)
	if n := e.count(`select count(*) from weighing where section_id = $1 and date = $2 and deleted_at is null`, h1, day); n != 0 {
		t.Fatalf("dry run wrote %d rows", n)
	}
	w := e.post(owner, telita, h1, day, "F", map[string]any{"avgWeightG": 2553})
	wantBody(t, w, http.StatusCreated, `"sapt":21`, `"guideWeek":20`, `"guideG":2370`, `"diffPct":7.72`, `"status":"abatere"`,
		`"code":"WEIGHT_GUIDE"`, "Cântărire salvată · H1 ♀ 2\u202f553 g",
		"H1 ♀: 2\u202f553 g, cu 7,7% peste ghidul de 2\u202f370 g de la sfârșitul SAPT 20 (prag ±5%). Verifică proba; poți salva.")
}

// Role and farm refusals: a vet on a past day, a viewer, another farm.
func TestCreateWeighingForbiddenSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	hirb := seededFarm(t, e.d.App, "hirbovat")
	telita := seededFarm(t, e.d.App, "telita")
	vet := seededUser(t, e.d.App, "dr.ceban")
	viewer := auth.Principal{UserID: uuid.New(), Name: "Viewer", Role: auth.Viewer, FarmIDs: []uuid.UUID{hirb}}
	h51 := e.section(hirb, "H5.1")
	h1 := e.section(telita, "H1")
	extra := map[string]any{"avgWeightG": 4010}

	wantBody(t, e.post(vet, hirb, h51, testdb.Today.AddDays(-1), "F", extra), http.StatusForbidden, `"code":"PAST_DAY_VET"`)
	wantBody(t, e.post(viewer, hirb, h51, testdb.Today, "F", extra), http.StatusForbidden)
	if vet.CanSeeFarm(telita) {
		t.Skip("the vet sees Telița")
	}
	wantBody(t, e.post(vet, telita, h1, testdb.Today, "F", extra), http.StatusForbidden, `"code":"FARM_FORBIDDEN"`)
}

// A weighing dated inside a closed series' cycle is 409 SERIES_CLOSED.
func TestCreateWeighingSeriesClosedSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	hirb := seededFarm(t, e.d.App, "hirbovat")
	owner := seededUser(t, e.d.App, "ion.rusu")
	h51 := e.section(hirb, "H5.1")
	day := timex.MustDay(2025, time.June, 15)
	if _, err := e.d.App.Exec(t.Context(), `update series set status = 'closed' where id in
		(select series_id from cycle where farm_id = $1 and start_date <= $2 and coalesce(end_date, $2) >= $2)`,
		hirb, day); err != nil {
		t.Skipf("cannot close the series here: %v", err)
	}
	wantBody(t, e.post(owner, hirb, h51, day, "F", map[string]any{"avgWeightG": 3000}), http.StatusConflict, `"code":"SERIES_CLOSED"`)
}
