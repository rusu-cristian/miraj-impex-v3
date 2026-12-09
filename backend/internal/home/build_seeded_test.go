package home_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/home"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb/seed"
)

func TestMain(m *testing.M) { seed.Main(m) }

type obj = map[string]any

func farmID(t *testing.T, db dbq.DBTX, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.QueryRow(t.Context(), `select id from farm where name_key = $1`, key).Scan(&id); err != nil {
		t.Fatalf("farm %q: %v", key, err)
	}
	return id
}

// userID is the seeded user with login.
func userID(t *testing.T, db dbq.DBTX, login string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.QueryRow(t.Context(), `select id from app_user where login = $1`, login).Scan(&id); err != nil {
		t.Fatalf("user %q: %v", login, err)
	}
	return id
}

// build runs home.Build for p at 18.11.2026 (the testdb clock, 12:00) or at now.
func build(t *testing.T, db dbq.DBTX, p auth.Principal, now time.Time) (home.Response, []byte) {
	t.Helper()
	res, err := home.Build(t.Context(), db, home.Input{Principal: p, Today: testdb.Today, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}

func decode(t *testing.T, body []byte) obj {
	t.Helper()
	var o obj
	if err := json.Unmarshal(body, &o); err != nil {
		t.Fatal(err)
	}
	return o
}

// keysOf is the top-level keys of a JSON object in body order.
func keysOf(t *testing.T, body []byte) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(body)))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func list(t *testing.T, o obj, key string) []obj {
	t.Helper()
	raw, ok := o[key].([]any)
	if !ok {
		t.Fatalf("%q is %T, want a list", key, o[key])
	}
	out := make([]obj, len(raw))
	for i, r := range raw {
		out[i], _ = r.(obj)
	}
	return out
}

func strs(rows []obj, key string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i], _ = r[key].(string)
	}
	return out
}

func block(t *testing.T, o obj, key string) obj {
	t.Helper()
	b, ok := o[key].(obj)
	if !ok {
		t.Fatalf("%q is %T, want an object", key, o[key])
	}
	return b
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

const (
	hFeedTitle1 = "H7.1 · Hrană zilnică ♀ găini"
	hFeedTitle2 = "H7.2 · Hrană zilnică ♀ găini"
)

// TestHomeOwnerSeeded: S2 owner at 18.11.2026 (M8 T7).
func TestHomeOwnerSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	res, body := build(t, d.App, auth.Principal{Role: auth.Owner, Name: "Proprietar"}, testdb.Now())
	if _, ok := res.(home.OwnerHome); !ok {
		t.Fatalf("response is %T, want OwnerHome", res)
	}
	eq(t, "keys", keysOf(t, body), []string{"role", "header", "track", "alerts", "unpriced", "stock", "farms", "asOf"})
	o := decode(t, body)
	eq(t, "header", o["header"], "Seria 2026 · 18.11.2026 · 2 ferme")

	al := block(t, o, "alerts")
	eq(t, "alerts.sub", al["sub"], "4 alerte · toate fermele · 18.11.2026")
	items := list(t, al, "items")
	eq(t, "item kinds", strs(items, "kind"), []string{"lay", "lay", "missing", "missing"})
	eq(t, "item titles", strs(items, "title"), []string{
		"H5 · ouat 45,3% · ghid 57,6% · −12,3 pct", "H6 · ouat 34,9% · ghid 57,6% · −22,7 pct",
		"H7.1 · hrană ♀ – lipsă", "H7.2 · hrană ♀ – lipsă",
	})

	up := block(t, o, "unpriced")
	eq(t, "unpriced count/kg/from", []any{up["count"], up["kg"], up["from"]}, []any{4.0, 18160.0, "2026-02-17"})
	eq(t, "unpriced note", up["note"], "Cea mai veche din 17.02.2026. Kg fără preț nu intră în cost.")
	by := list(t, up, "byType")
	eq(t, "byType", [][]any{
		{by[0]["farm"], by[0]["type"], by[0]["count"], by[0]["kg"]},
		{by[1]["farm"], by[1]["type"], by[1]["count"], by[1]["kg"]},
	}, [][]any{{"Hîrbovăț", "Breeder 2", 2.0, 11000.0}, {"Hîrbovăț", "Cocoși", 2.0, 7160.0}})
	if len(by) != 2 {
		t.Errorf("byType has %d rows, want 2", len(by))
	}

	stock := list(t, o, "stock")
	eq(t, "stock farms", strs(stock, "farm"), []string{"Hîrbovăț", "Hîrbovăț", "Telița"})
	eq(t, "Telița lamp", stock[2]["lamp"], "oprit")
	if n := len(list(t, o, "farms")); n != 2 {
		t.Errorf("farm cards = %d, want 2", n)
	}
	track := block(t, o, "track")
	if n := len(list(t, track, "lanes")); n != 2 {
		t.Errorf("track lanes = %d, want 2", n)
	}
}

// priceKeys are the keys a viewer's or vet's body must never hold (§3.1, D64, D200).
var priceKeys = []string{"lei", "pricePerKg", "totalLei", "cost", "unpriced"}

func walkKeys(v any, f func(key string)) {
	switch x := v.(type) {
	case obj:
		for k, c := range x {
			f(k)
			walkKeys(c, f)
		}
	case []any:
		for _, c := range x {
			walkKeys(c, f)
		}
	}
}

// TestHomeViewerSeeded: the owner's layout without Livrări fără preț, over
// the viewer's farm only, and no price key anywhere.
func TestHomeViewerSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	p := auth.Principal{Role: auth.Viewer, Name: "Observator", FarmIDs: []uuid.UUID{farmID(t, d.App, "hirbovat")}}
	_, body := build(t, d.App, p, testdb.Now())
	eq(t, "keys", keysOf(t, body), []string{"role", "header", "track", "alerts", "stock", "farms", "asOf"})
	o := decode(t, body)
	walkKeys(o, func(k string) {
		for _, bad := range priceKeys {
			if strings.EqualFold(k, bad) {
				t.Errorf("the viewer's body has a %q key", k)
			}
		}
	})
	if n := len(list(t, o, "farms")); n != 1 {
		t.Errorf("farm cards = %d, want 1", n)
	}
	eq(t, "item kinds", strs(list(t, block(t, o, "alerts"), "items"), "kind"), []string{"lay", "lay", "missing", "missing"})
}

// TestHomeManagerSeeded: S2 manager (Ion Rusu, both farms).
func TestHomeManagerSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	p := auth.Principal{UserID: userID(t, d.App, "ion.rusu"), Role: auth.Manager, Name: "Ion Rusu", FarmIDs: []uuid.UUID{farmID(t, d.App, "hirbovat"), farmID(t, d.App, "telita")}}
	_, body := build(t, d.App, p, testdb.Now())
	eq(t, "keys", keysOf(t, body), []string{"role", "header", "alerts", "missing", "feedDays", "entryKeys", "today", "asOf"})
	o := decode(t, body)
	eq(t, "header", o["header"], "Seria 2026 · 18.11.2026 · Hîrbovăț SAPT 59")
	al := block(t, o, "alerts")
	eq(t, "alerts.sub", al["sub"], "2 alerte · fermele tale · 18.11.2026")
	eq(t, "item kinds", strs(list(t, al, "items"), "kind"), []string{"lay", "lay"})

	m := block(t, o, "missing")
	eq(t, "missing.sub", m["sub"], "fermele tale · azi de la 12:00 · ultimele 7 zile")
	rows := list(t, m, "rows")
	eq(t, "missing titles", strs(rows, "title"), []string{hFeedTitle1, hFeedTitle2})
	eq(t, "missing subs", strs(rows, "sub"), []string{
		"13.11.2026 · SAPT 58 · ♀ 4\u202f224 în viață · ieri 155 g", "13.11.2026 · SAPT 58 · ♀ 2\u202f691 în viață · ieri 155 g",
	})
	eq(t, "missing actions", strs(rows, "action"), []string{"Completează", "Completează"})
	if n := len(list(t, o, "feedDays")); n != 3 {
		t.Errorf("feedDays = %d rows, want 3", n)
	}
	eq(t, "entry keys", strs(list(t, o, "entryKeys"), "key"), []string{"daily", "feed-daily", "weighing", "transfer", "sale", "delivery"})
	groups := list(t, o, "today")
	eq(t, "today types", strs(groups, "type"), []string{"vanzare"})
	eq(t, "today title", strs(groups, "title"), []string{"Hîrbovăț · Vânzare"})
}

// TestHomeVetSeeded: S2 vet on Hîrbovăț: no alerts, the 13.11 rows locked.
func TestHomeVetSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	p := auth.Principal{UserID: userID(t, d.App, "dr.ceban"), Role: auth.Vet, Name: "Dr. Ceban", FarmIDs: []uuid.UUID{farmID(t, d.App, "hirbovat")}}
	_, body := build(t, d.App, p, testdb.Now())
	eq(t, "keys", keysOf(t, body), []string{"role", "header", "missing", "entryKeys", "today", "asOf"})
	o := decode(t, body)
	eq(t, "header", o["header"], "18.11.2026 · Hîrbovăț · SAPT 59")
	m := block(t, o, "missing")
	eq(t, "missing.sub", m["sub"], "Hîrbovăț · azi de la 12:00 · ultimele 7 zile")
	rows := list(t, m, "rows")
	eq(t, "titles", strs(rows, "title"), []string{hFeedTitle1, hFeedTitle2})
	eq(t, "tags", strs(rows, "tag"), []string{"blocat", "blocat"})
	eq(t, "subs", strs(rows, "sub"), []string{
		"13.11.2026 · SAPT 58 · zi trecută · o completează managerul", "13.11.2026 · SAPT 58 · zi trecută · o completează managerul",
	})
	for _, r := range rows {
		if r["locked"] != true || r["action"] != nil {
			t.Errorf("row %v: want locked and no action", r["title"])
		}
	}
	eq(t, "entry keys", strs(list(t, o, "entryKeys"), "key"), []string{"daily", "feed-daily", "weighing"})
	eq(t, "today types", strs(list(t, o, "today"), "type"), []string{"mortalitate", "oua", "hrana"})
	walkKeys(o, func(k string) {
		for _, bad := range priceKeys {
			if strings.EqualFold(k, bad) {
				t.Errorf("the vet's body has a %q key", k)
			}
		}
	})
}

// TestHomeEmptyFarmSeeded: a manager of Telița only gets the S2 empty-farm
// board; a vet without a farm gets the no-access home (D88).
func TestHomeEmptyFarmSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	mgr := auth.Principal{Role: auth.Manager, Name: "Manager", FarmIDs: []uuid.UUID{farmID(t, d.App, "telita")}}
	_, body := build(t, d.App, mgr, testdb.Now())
	o := decode(t, body)
	eq(t, "header", o["header"], "Telița · 18.11.2026")
	al := block(t, o, "alerts")
	eq(t, "alerts.sub", al["sub"], "Telița · 18.11.2026")
	eq(t, "alerts.empty", al["empty"], obj{"label": "nimic de verificat", "hint": "Telița e goală din 28.02.2026; alertele apar cu ciclul nou."})
	m := block(t, o, "missing")
	eq(t, "missing.empty", m["empty"], obj{"label": "nimic lipsă", "hint": "Telița e goală din 28.02.2026. Aici apar doar secțiunile cu păsări."})
	if len(list(t, m, "rows")) != 0 || len(list(t, al, "items")) != 0 {
		t.Error("an empty farm has items or rows")
	}
	reason := "Telița e goală din 28.02.2026. Intrările se deschid cu ciclul nou."
	for _, k := range list(t, o, "entryKeys") {
		if k["key"] == "delivery" {
			eq(t, "delivery", []any{k["enabled"], k["reason"]}, []any{true, nil})
			continue
		}
		eq(t, "key "+k["key"].(string), []any{k["enabled"], k["reason"]}, []any{false, reason})
	}

	telita := auth.Principal{UserID: userID(t, d.App, "dr.ceban"), Role: auth.Vet, Name: "Dr. Ceban", FarmIDs: []uuid.UUID{farmID(t, d.App, "telita")}}
	_, body = build(t, d.App, telita, testdb.Now())
	eq(t, "telita vet today", decode(t, body)["today"], []any{})

	vet := auth.Principal{Role: auth.Vet, Name: "Dr. Fără", FarmIDs: []uuid.UUID{}}
	res, body := build(t, d.App, vet, testdb.Now())
	if _, ok := res.(home.NoFarmHome); !ok {
		t.Fatalf("response is %T, want NoFarmHome", res)
	}
	eq(t, "keys", keysOf(t, body), []string{"role", "header", "empty", "asOf"})
	o = decode(t, body)
	eq(t, "header", o["header"], "18.11.2026")
	eq(t, "empty", o["empty"], obj{"label": "Nu ai acces la nicio fermă.", "hint": "Cere proprietarului să te adauge la ferma la care lucrezi."})
}

// TestHomeBeforeCutoffSeeded: at 10:40 the Lipsesc date sub line names the
// time and today is not in the window yet.
func TestHomeBeforeCutoffSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	p := auth.Principal{Role: auth.Vet, Name: "Dr. Ceban", FarmIDs: []uuid.UUID{farmID(t, d.App, "hirbovat")}}
	now := time.Date(2026, time.November, 18, 10, 40, 0, 0, timex.Chisinau)
	_, body := build(t, d.App, p, now)
	eq(t, "missing.sub", block(t, decode(t, body), "missing")["sub"], "Hîrbovăț · 10:40 · ultimele 7 zile")
}
