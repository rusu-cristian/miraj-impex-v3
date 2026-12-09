package history_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/history"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// fixture is the seeded database and the callers of the dev seed.
type fixture struct {
	t                  *testing.T
	d                  *testdb.DB
	owner, manager     auth.Principal
	telitaManager, vet auth.Principal
	viewer             auth.Principal
	hirbovat, telita   uuid.UUID
	daily1711          uuid.UUID // the vet's 17.11 Zilnic, corrected on 18.11
	vetID, managerID   uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	d := testdb.NewSeeded(t)
	f := &fixture{t: t, d: d}
	one := func(sql string, args ...any) (id uuid.UUID) {
		if err := d.App.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.hirbovat = one(`select id from farm where name_key = 'hirbovat'`)
	f.telita = one(`select id from farm where name_key = 'telita'`)
	both := []uuid.UUID{f.telita, f.hirbovat}
	f.owner = auth.Principal{UserID: one(`select id from app_user where login = 'proprietar'`), Name: "Proprietar", Role: auth.Owner}
	f.managerID = one(`select id from app_user where login = 'ion.rusu'`)
	f.manager = auth.Principal{UserID: f.managerID, Name: "Ion Rusu", Role: auth.Manager, FarmIDs: both}
	f.telitaManager = auth.Principal{UserID: f.managerID, Name: "Ion Rusu", Role: auth.Manager, FarmIDs: []uuid.UUID{f.telita}}
	f.vetID = one(`select id from app_user where login = 'dr.ceban'`)
	f.vet = auth.Principal{UserID: f.vetID, Name: "Dr. Ceban", Role: auth.Vet, FarmIDs: []uuid.UUID{f.hirbovat}}
	f.viewer = auth.Principal{UserID: one(`select id from app_user where login = 'observator'`), Name: "Observator exemplu", Role: auth.Viewer, FarmIDs: both}
	f.daily1711 = one(`select entry_id from audit_log where action = 'update'`)
	return f
}

// call serves GET /api/audit?query as p through the handler.
func (f *fixture) call(p auth.Principal, query string) *httptest.ResponseRecorder {
	f.t.Helper()
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
	history.NewHandler(history.NewService(db.NewStore(f.d.App), f.d.Clock)).Routes(mux, httpx.NewChain(withCaller))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/audit?"+query, nil))
	return rec
}

// list is a 200 answer decoded.
func (f *fixture) list(p auth.Principal, query string) history.Response {
	f.t.Helper()
	rec := f.call(p, query)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("GET /api/audit?%s: %d %s", query, rec.Code, rec.Body)
	}
	var res history.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		f.t.Fatal(err)
	}
	return res
}

// refused is a non-200 answer's status, code and first issue message (or the
// error's message).
func (f *fixture) refused(p auth.Principal, query string) (int, string, string) {
	f.t.Helper()
	rec := f.call(p, query)
	var b httpx.ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		f.t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	return rec.Code, b.Error.Code, b.Error.Message
}

// correct writes one more correction of the 17.11 Zilnic at 18.11 at hh:mm.
func (f *fixture) correct(hour, minute int, from, to int64, reason string) {
	f.t.Helper()
	at := time.Date(2026, 11, 18, hour, minute, 0, 0, timex.Chisinau)
	day := timex.MustDay(2026, 11, 17)
	kind, summary, why := dbq.EntryKindDaily, "Mortalitate · 4 secțiuni", reason
	err := audit.Write(f.t.Context(), dbq.New(f.d.App), audit.Row{
		At: at, UserID: &f.managerID, Action: dbq.AuditActionUpdate, Entity: "entry", EntityID: f.daily1711,
		EntryID: &f.daily1711, EntryKind: &kind, RecordTypes: []string{"mortalitate"}, FarmIDs: []uuid.UUID{f.hirbovat},
		RecordDate: &day, Reason: &why, Summary: &summary, Source: dbq.RecordSourceManual,
		Changes: []audit.Change{{Key: "H5.2 · găini moarte", Section: "H5.2", Sex: dbq.SexF, Field: "mortality", Old: audit.Int(from), New: audit.Int(to)}},
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func labels(us []history.UserOption) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, u.Label)
	}
	return out
}

func chipTypes(cs []history.Chip) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Type)
	}
	return out
}

// TestListSeeded: the S17 board on the dev seed as of 18.11.2026 (§7.10): the
// one correction of the 17.11 Zilnic is the one listed row, for the owner and
// for a manager, with the filters of the board.
func TestListSeeded(t *testing.T) {
	f := newFixture(t)

	res := f.list(f.owner, "")
	if res.Period.Label != "22.10–18.11.2026" || res.Period.Kind != "weeks" || res.Period.Weeks != 4 {
		t.Errorf("period = %+v", res.Period)
	}
	if res.Sub != "1 modificare · 22.10–18.11.2026 · cele mai noi întâi" || res.Total != 1 || res.Next != nil || res.Banner != nil {
		t.Errorf("sub %q total %d next %v banner %v", res.Sub, res.Total, res.Next, res.Banner)
	}
	// The plain creates (the vet's 17.11 Zilnic, the migration rows) are not listed.
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %d", len(res.Rows))
	}
	r := res.Rows[0]
	if r.User == nil || r.User.Name != "Ion Rusu" || r.User.Role != "manager" || r.Action != "update" || r.ActionLabel != "corectat" ||
		r.Summary == nil || *r.Summary != "Mortalitate · 4 secțiuni" || r.RecordDate == nil || r.RecordDate.String() != "2026-11-17" ||
		r.Sapt == nil || *r.Sapt != 59 || r.Farm != "Hîrbovăț" || r.Source != "manual" || r.VoiceTranscript != nil ||
		r.Link == nil || *r.Link != "/ferme/hirbovat?zi=2026-11-17" || r.EntryID == nil || *r.EntryID != f.daily1711 ||
		r.Reason == nil || *r.Reason != "Numărătoare refăcută: 2 găini găsite moarte sub hrănitoare." {
		t.Errorf("row = %+v", r)
	}
	if len(r.Changes) != 1 || r.Changes[0].Key != "H5.2 · găini moarte" || !r.Changes[0].Old.Equal(audit.Int(1)) || !r.Changes[0].New.Equal(audit.Int(3)) {
		t.Errorf("changes = %+v", r.Changes)
	}
	if got, want := labels(res.Users), []string{"Dr. Ceban · veterinar", "Ion Rusu · manager", "Proprietar (tu)"}; !slices.Equal(got, want) {
		t.Errorf("users = %q", got)
	}
	wantChips := []string{"mortalitate", "sacrificare", "transfer", "vanzare", "hrana", "livrare", "pret", "cantarire", "oua"}
	if got := chipTypes(res.Chips); !slices.Equal(got, wantChips) {
		t.Errorf("chips = %q, want %q", got, wantChips)
	}
	if len(res.Farms) != 2 || res.Farms[0].Name != "Hîrbovăț" || res.Farms[1].Name != "Telița" {
		t.Errorf("farms = %+v", res.Farms)
	}

	// The manager sees the same row; his own option comes last.
	m := f.list(f.manager, "")
	if m.Total != 1 || len(m.Rows) != 1 || m.Rows[0].ID != r.ID {
		t.Errorf("manager: total %d rows %d", m.Total, len(m.Rows))
	}
	if got := labels(m.Users); got[len(got)-1] != "Manager (tu)" {
		t.Errorf("manager users = %q", got)
	}
	// A manager of Telița only: the row's farm_ids do not overlap his.
	if tm := f.list(f.telitaManager, ""); tm.Total != 0 || len(tm.Rows) != 0 || tm.Sub != "0 modificări · 22.10–18.11.2026 · cele mai noi întâi" {
		t.Errorf("telița manager: total %d rows %d sub %q", tm.Total, len(tm.Rows), tm.Sub)
	}

	// Filters: a type with no row, the matching one, a user, a farm.
	for _, tc := range []struct {
		query string
		total int64
	}{
		{"types=vanzare", 0}, {"types=vanzare,mortalitate", 1}, {"userId=" + f.managerID.String(), 1},
		{"userId=" + f.vetID.String(), 0}, {"farmId=" + f.telita.String(), 0}, {"farmId=" + f.hirbovat.String(), 1},
		{"period=weeks:1", 1}, {"period=all", 1}, {"period=interval:2026-10-01,2026-11-17", 0},
	} {
		if got := f.list(f.owner, tc.query).Total; got != tc.total {
			t.Errorf("%s: total %d, want %d", tc.query, got, tc.total)
		}
	}
}

// TestListEntry: the one-record view lists the record's whole history, past
// the period, under the banner (§7.10).
func TestListEntry(t *testing.T) {
	f := newFixture(t)
	res := f.list(f.owner, "period=weeks:1&entryId="+f.daily1711.String())
	wantBanner := "Vezi doar modificările înregistrării Mortalitate · 4 secțiuni · ziua 17.11.2026 · Hîrbovăț, din tot istoricul."
	if res.Banner == nil || *res.Banner != wantBanner || len(res.Rows) != 1 || res.Total != 1 || res.Period.Kind != "all" {
		t.Errorf("banner %v rows %d total %d period %+v", res.Banner, len(res.Rows), res.Total, res.Period)
	}
	// A manager without the entry's farm learns nothing about it.
	if code, c, _ := f.refused(f.telitaManager, "entryId="+f.daily1711.String()); code != http.StatusNotFound || c != httpx.CodeNotFound {
		t.Errorf("telița manager: %d %s", code, c)
	}
}

// TestListRefusals: who is refused, and the parameter errors.
func TestListRefusals(t *testing.T) {
	f := newFixture(t)
	forbidden := "Nu ai acces la Istoric modificări."
	for _, p := range []auth.Principal{f.vet, f.viewer} {
		if code, c, msg := f.refused(p, ""); code != http.StatusForbidden || c != httpx.CodeForbidden || msg != forbidden {
			t.Errorf("%s: %d %s %q", p.Role, code, c, msg)
		}
	}
	// Refused before any parameter is read.
	if code, _, msg := f.refused(f.vet, "types=bogus"); code != http.StatusForbidden || msg != forbidden {
		t.Errorf("vet with a bad parameter: %d %q", code, msg)
	}
	future := "Până la 20.11.2026 e în viitor. Alege o dată până la 18.11.2026."
	if code, c, msg := f.refused(f.owner, "period=interval:2026-11-01,2026-11-20"); code != http.StatusBadRequest || c != httpx.CodeValidation || msg != future {
		t.Errorf("future interval: %d %s %q", code, c, msg)
	}
	for _, q := range []string{
		"types=bogus", "types=", "period=cycle", "period=weeks:9999", "limit=0", "limit=101", "limit=x", "cursor=!", "userId=x",
		"farmId=x", "entryId=x", "nope=1", "limit=1&limit=2",
	} {
		if code, c, _ := f.refused(f.owner, q); code != http.StatusBadRequest || c != httpx.CodeValidation {
			t.Errorf("%s: %d %s", q, code, c)
		}
	}
	// A manager's farm filter outside his farms; an owner's unknown farm.
	if code, c, _ := f.refused(f.telitaManager, "farmId="+f.hirbovat.String()); code != http.StatusForbidden || c != httpx.CodeFarmForbidden {
		t.Errorf("manager farm: %d %s", code, c)
	}
	if code, c, _ := f.refused(f.owner, "farmId="+uuid.NewString()); code != http.StatusNotFound || c != httpx.CodeNotFound {
		t.Errorf("owner unknown farm: %d %s", code, c)
	}
}

// TestListPaging: keyset pages, newest first, the seeded correction last
// (M9 Q14), and a voice create with its transcript listed (A10).
func TestListPaging(t *testing.T) {
	f := newFixture(t)
	f.correct(11, 0, 3, 4, "Corecția a doua.")
	f.correct(12, 0, 4, 5, "Corecția a treia.")
	f.correct(12, 0, 5, 6, "Aceeași oră, id mai mare.")

	first := f.list(f.owner, "limit=2")
	if len(first.Rows) != 2 || first.Next == nil || first.Total != 4 {
		t.Fatalf("page 1: rows %d next %v total %d", len(first.Rows), first.Next, first.Total)
	}
	second := f.list(f.owner, "limit=2&cursor="+*first.Next)
	if len(second.Rows) != 2 || second.Next != nil || second.Total != 4 {
		t.Fatalf("page 2: rows %d next %v total %d", len(second.Rows), second.Next, second.Total)
	}
	all := append(first.Rows, second.Rows...)
	var ids []int64
	for _, r := range all {
		ids = append(ids, r.ID)
	}
	if !slices.IsSortedFunc(all, func(a, b history.Row) int {
		if c := b.At.Time.Compare(a.At.Time); c != 0 {
			return c
		}
		return int(b.ID - a.ID)
	}) || len(slices.Compact(slices.Clone(ids))) != 4 {
		t.Errorf("order of ids %v", ids)
	}
	if last := all[3]; last.Reason == nil || *last.Reason != "Numărătoare refăcută: 2 găini găsite moarte sub hrănitoare." {
		t.Errorf("the seeded correction is not last: %+v", last)
	}

	transcript := "Am pus douăzeci de găini moarte în H5.1."
	day, kind := timex.MustDay(2026, 11, 18), dbq.EntryKindDaily
	entry := f.daily1711
	err := audit.Write(t.Context(), dbq.New(f.d.App), audit.Row{
		At: time.Date(2026, 11, 18, 9, 0, 0, 0, timex.Chisinau), UserID: &f.vetID, Action: dbq.AuditActionCreate, Entity: "entry",
		EntityID: entry, EntryKind: &kind, RecordTypes: []string{"mortalitate"}, FarmIDs: []uuid.UUID{f.hirbovat},
		RecordDate: &day, Source: dbq.RecordSourceVoice, VoiceTranscript: &transcript,
	})
	if err != nil {
		t.Fatal(err)
	}
	voice := f.list(f.owner, "types=mortalitate&limit=100")
	if voice.Total != 5 {
		t.Fatalf("total %d, want 5", voice.Total)
	}
	var found *history.Row
	for i := range voice.Rows {
		if voice.Rows[i].Action == "create" {
			found = &voice.Rows[i]
		}
	}
	if found == nil || found.VoiceTranscript == nil || *found.VoiceTranscript != transcript || found.ActionLabel != "adăugat cu vocea" || found.Source != "voice" {
		t.Errorf("voice create = %+v", found)
	}
}
