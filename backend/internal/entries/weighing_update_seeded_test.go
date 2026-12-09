package entries_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// weighingEntry is the seeded 10.11.2026 H5.1 ♀ weighing of Hîrbovăț (3 960 g,
// CV 8,1, uniformity 79, sample 60) with the env around it.
type weighingEntry struct {
	weighingEnv
	farm, section, id uuid.UUID
	version           string
}

func newWeighingEntry(t *testing.T) weighingEntry {
	t.Helper()
	e := weighingEntry{weighingEnv: newWeighingEnv(t)}
	e.farm = seededFarm(t, e.d.App, "hirbovat")
	e.section = e.section2("H5.1")
	if err := e.d.App.QueryRow(t.Context(), `select w.entry_id from weighing w where w.section_id = $1 and w.date = '2026-11-10'
		and w.sex = 'F' and w.deleted_at is null`, e.section).Scan(&e.id); err != nil {
		t.Fatal(err)
	}
	e.refreshVersion()
	return e
}

func (e *weighingEntry) section2(code string) uuid.UUID { return e.weighingEnv.section(e.farm, code) }

func (e *weighingEntry) refreshVersion() {
	var at time.Time
	if err := e.d.App.QueryRow(e.t.Context(), `select coalesce(updated_at, created_at) from entry where id = $1`, e.id).Scan(&at); err != nil {
		e.t.Fatal(err)
	}
	e.version = at.UTC().Format("2006-01-02T15:04:05.000000Z07:00")
}

func (e *weighingEntry) path(suffix string) string { return "/api/entries/" + e.id.String() + suffix }

// put sends a PUT with the stored key and the given avg and optionals.
func (e *weighingEntry) put(p auth.Principal, values map[string]any, extra map[string]any) *httptest.ResponseRecorder {
	e.t.Helper()
	v := map[string]any{"farmId": e.farm, "date": "2026-11-10", "sectionId": e.section, "sex": "F",
		"avgWeightG": 3960, "cvPct": 8.1, "uniformityPct": 79, "sampleSize": 60}
	for k, x := range values {
		v[k] = x
	}
	body := map[string]any{"ifVersion": e.version, "values": v}
	for k, x := range extra {
		body[k] = x
	}
	return e.do(p, http.MethodPut, e.path(""), body)
}

// T9 criterion 2: the entry read of the seeded weighing and its actions.
func TestReadWeighingEntrySeeded(t *testing.T) {
	e := newWeighingEntry(t)
	owner := seededUser(t, e.d.App, "proprietar")
	w := e.do(owner, http.MethodGet, e.path(""), nil)
	wantBody(t, w, http.StatusOK, `"kind":"weighing"`, `"date":"2026-11-10"`, `"sex":"F"`, `"avgWeightG":3960`,
		`"cvPct":8.1`, `"uniformityPct":79`, `"sampleSize":60`, `"code":"H5.1"`)
	var got struct {
		Actions map[string]bool `json:"actions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Actions["edit"] || !got.Actions["correct"] || !got.Actions["delete"] {
		t.Errorf("owner actions = %v, want edit false, correct and delete true", got.Actions)
	}
	// The vet on the day of creation edits his own; on another day he can do nothing.
	vet := seededUser(t, e.d.App, "dr.ceban")
	if _, err := e.d.App.Exec(t.Context(), `update entry set created_by = $2 where id = $1`, e.id, vet.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.App.Exec(t.Context(), `update entry set created_at = $2 where id = $1`, e.id, testdb.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(e.do(vet, http.MethodGet, e.path(""), nil).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Actions["edit"] {
		t.Errorf("vet actions on the creation day = %v, want edit", got.Actions)
	}
	if _, err := e.d.App.Exec(t.Context(), `update entry set created_at = $2 where id = $1`, e.id, testdb.Now().AddDate(0, 0, -8)); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(e.do(vet, http.MethodGet, e.path(""), nil).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Actions["edit"] || got.Actions["correct"] || got.Actions["delete"] {
		t.Errorf("vet actions another day = %v, want none", got.Actions)
	}
}

// T9 criterion 3: the correction (PUT), its refusals, dry run and undo.
func TestUpdateWeighingSeeded(t *testing.T) {
	e := newWeighingEntry(t)
	mgr := seededUser(t, e.d.App, "ion.rusu")
	reason := "Cântar recalibrat."

	wantBody(t, e.put(mgr, map[string]any{"avgWeightG": 3980}, nil), http.StatusBadRequest, `"path":"reason"`, "Motiv lipsă.")
	wantBody(t, e.put(mgr, nil, map[string]any{"reason": reason}), http.StatusUnprocessableEntity, "Nu ai schimbat nicio cifră.")
	wantBody(t, e.put(mgr, map[string]any{"sectionId": e.section2("H5.2"), "avgWeightG": 3980}, map[string]any{"reason": reason}),
		http.StatusBadRequest, `"path":"values.sectionId"`)
	wantBody(t, e.put(mgr, map[string]any{"sex": "M", "avgWeightG": 3980}, map[string]any{"reason": reason}),
		http.StatusBadRequest, `"path":"values.sex"`)

	dry := e.put(mgr, map[string]any{"avgWeightG": 3980}, map[string]any{"dryRun": true})
	wantBody(t, dry, http.StatusOK, `"alive":[]`, `"checkedDays":0`, `"field":"avgWeightG"`)
	if n := e.count(`select count(*) from weighing where entry_id = $1 and avg_weight_g = 3960`, e.id); n != 1 {
		t.Fatalf("dry run changed the row")
	}

	w := e.put(mgr, map[string]any{"avgWeightG": 3980}, map[string]any{"reason": reason})
	wantBody(t, w, http.StatusOK, "Corecție salvată · H5.1 ♀ masă medie 3 960 → 3 980 g")
	var action string
	var changes string
	var corrected bool
	if err := e.d.App.QueryRow(t.Context(), `select a.action::text, a.changes::text, e.corrected from audit_log a join entry e on e.id = a.entry_id
		where a.entry_id = $1 and a.action = 'update'`, e.id).Scan(&action, &changes, &corrected); err != nil {
		t.Fatal(err)
	}
	var ch []map[string]any
	if err := json.Unmarshal([]byte(changes), &ch); err != nil || len(ch) != 1 || ch[0]["key"] != "H5.1 ♀ · masă medie" ||
		ch[0]["field"] != "avgWeightG" || ch[0]["old"] != 3960.0 || ch[0]["new"] != 3980.0 || !corrected {
		t.Errorf("audit changes = %s (corrected %v) %v", changes, corrected, err)
	}

	// Undo of the correction: the values come back.
	e.refreshVersion()
	u := e.do(mgr, http.MethodPost, e.path("/undo"), map[string]any{})
	t.Logf("undo: %d %s", u.Code, u.Body)
	if u.Code != http.StatusOK {
		t.Fatalf("undo = %d %s", u.Code, u.Body)
	}
	if n := e.count(`select count(*) from weighing where entry_id = $1 and avg_weight_g = 3960 and cv_pct = 8.1`, e.id); n != 1 {
		t.Errorf("row after the undo not back to 3960")
	}
}

// T9 criterion 3: a vet edits his own new weighing the same day without a
// Motiv; on another day it is 403 with the S16 sentence.
func TestUpdateWeighingVetSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	farm := seededFarm(t, e.d.App, "hirbovat")
	vet := seededUser(t, e.d.App, "dr.ceban")
	h51 := e.section(farm, "H5.1")
	c := e.post(vet, farm, h51, testdb.Today, "F", map[string]any{"avgWeightG": 4010})
	wantBody(t, c, http.StatusCreated)
	var created entries.WeighingResponse
	if err := json.Unmarshal(c.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	put := func(date string) *httptest.ResponseRecorder {
		return e.do(vet, http.MethodPut, "/api/entries/"+created.Entry.ID.String(), map[string]any{
			"ifVersion": created.Entry.Version,
			"values":    map[string]any{"farmId": farm, "date": date, "sectionId": h51, "sex": "F", "avgWeightG": 4020},
		})
	}
	wantBody(t, put(testdb.Today.String()), http.StatusOK, "Cântărire salvată · H5.1 ♀ 4 020 g")
	// Another day: the entry moves to yesterday, the vet may do nothing with it.
	if _, err := e.d.App.Exec(t.Context(), `update entry set created_at = $2 where id = $1`, created.Entry.ID, testdb.Now().AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	var v string
	var at time.Time
	if err := e.d.App.QueryRow(t.Context(), `select coalesce(updated_at, created_at) from entry where id = $1`, created.Entry.ID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	v = at.UTC().Format("2006-01-02T15:04:05.000000Z07:00")
	created.Entry.Version = v
	w := put(testdb.Today.String())
	t.Logf("vet other day: %d %s", w.Code, w.Body)
	if w.Code != http.StatusForbidden {
		t.Errorf("vet on another day = %d, want 403", w.Code)
	}
}

// T9 criterion 3: delete (dry run, Motiv, sectionId), restore, and a restore
// whose key another weighing took meanwhile.
func TestDeleteRestoreWeighingSeeded(t *testing.T) {
	e := newWeighingEntry(t)
	mgr := seededUser(t, e.d.App, "ion.rusu")
	reason := "Introdusă greșit."

	wantBody(t, e.do(mgr, http.MethodDelete, e.path(""), map[string]any{"reason": reason, "sectionId": e.section}),
		http.StatusBadRequest, `"path":"sectionId"`)
	dry := e.do(mgr, http.MethodDelete, e.path(""), map[string]any{"reason": reason, "dryRun": true})
	t.Logf("dry delete: %d %s", dry.Code, dry.Body)
	wantBody(t, dry, http.StatusOK, "Se șterge cântărirea introdusă de", "H5.1 ♀ 3 960 g.")
	del := e.do(mgr, http.MethodDelete, e.path(""), map[string]any{"reason": reason})
	wantBody(t, del, http.StatusOK, "Cântărire ștearsă · 10.11.2026 · H5.1 ♀")
	if n := e.count(`select count(*) from weighing where entry_id = $1 and deleted_at is null`, e.id); n != 0 {
		t.Fatalf("live weighing rows after the delete = %d", n)
	}
	// Another weighing takes the key: the restore is 409 ALREADY_ENTERED.
	owner := seededUser(t, e.d.App, "proprietar")
	wantBody(t, e.post(owner, e.farm, e.section, timex.MustDay(2026, time.November, 10), "F", map[string]any{"avgWeightG": 3900}), http.StatusCreated)
	wantBody(t, e.do(mgr, http.MethodPost, e.path("/restore"), map[string]any{}), http.StatusConflict, `"code":"ALREADY_ENTERED"`)
	// Free the key (delete the newer one) and restore.
	var other uuid.UUID
	if err := e.d.App.QueryRow(t.Context(), `select entry_id from weighing where section_id = $1 and date = '2026-11-10' and sex = 'F'
		and deleted_at is null`, e.section).Scan(&other); err != nil {
		t.Fatal(err)
	}
	wantBody(t, e.do(mgr, http.MethodDelete, "/api/entries/"+other.String(), map[string]any{"reason": reason}), http.StatusOK)
	wantBody(t, e.do(mgr, http.MethodPost, e.path("/restore"), map[string]any{}), http.StatusOK, "Cântărire restaurată · H5.1 ♀ 3 960 g")
	if n := e.count(`select count(*) from weighing where entry_id = $1 and deleted_at is null`, e.id); n != 1 {
		t.Errorf("live weighing rows after the restore = %d, want 1", n)
	}
}

// T9 criterion 4: EntryServable on the seed.
func TestEntryServableSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	rows, err := d.App.Query(ctx, `select e.id, e.kind::text, e.source::text from entry e where e.deleted_at is null`)
	if err != nil {
		t.Fatal(err)
	}
	type ent struct {
		id           uuid.UUID
		kind, source string
	}
	var all []ent
	for rows.Next() {
		var x ent
		if err := rows.Scan(&x.id, &x.kind, &x.source); err != nil {
			t.Fatal(err)
		}
		all = append(all, x)
	}
	rows.Close()
	var servable, multi int
	seen := map[string]int{}
	for _, x := range all {
		ok, err := entries.EntryServable(ctx, d.App, x.id, dbq.EntryKind(x.kind))
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case x.source == "migration" && x.kind != "weighing" && x.kind != "daily" && x.kind != "feed_daily" && x.kind != "delivery" && x.kind != "sale" && x.kind != "transfer":
			if ok {
				t.Errorf("entry %s (%s, migration) servable", x.id, x.kind)
			}
		case x.kind == "transfer" && !ok:
			multi++
		case ok:
			servable++
			seen[x.kind]++
		}
	}
	t.Logf("servable %d (%v), not-servable transfers %d", servable, seen, multi)
	for _, k := range []string{"daily", "feed_daily", "delivery", "sale", "weighing"} {
		if seen[k] == 0 {
			t.Errorf("no servable %s entry in the seed", k)
		}
	}
	if multi != 6 {
		t.Errorf("multi-pair transfers = %d, want 6", multi)
	}
}

var _ = db.NewStore
