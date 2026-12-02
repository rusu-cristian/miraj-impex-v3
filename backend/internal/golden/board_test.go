package golden_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/series"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The board-figure suite (plan M6 T13 criterion 5): the figures of the
// plan's Assumptions (boards S3, S4, VO-7 and the extracts), read through
// the real HTTP handlers of the M6 routes on the dev seed as of 18.11.2026
// 12:00, so the suite doesn't depend on the builders' internals. A figure
// is written at the board's decimals with "." (half away from zero), a
// null cell as "null" and a missing key as "absent". A figure that does
// not reproduce is reported with the computed value, never changed here.

// board is the seeded database behind the handlers, with the ids and the
// seed's users the figures need.
type board struct {
	d                    *testdb.DB
	hirbovat, telita     uuid.UUID
	seria2025, seria2026 uuid.UUID
	owner, viewer        auth.Principal // the seed's proprietar and observator
}

func newBoard(t *testing.T) *board {
	t.Helper()
	d := testdb.NewSeeded(t)
	return &board{
		d:        d,
		hirbovat: farmID(t, d.App, "hirbovat"), telita: farmID(t, d.App, "telita"),
		seria2025: seriesID(t, d.App, "seria2025"), seria2026: seriesID(t, d.App, "seria2026"),
		owner: seededPrincipal(t, d.App, "proprietar"), viewer: seededPrincipal(t, d.App, "observator"),
	}
}

// get serves GET path as p through the PeriodTable, farms and series
// handlers (the cmd/api wiring of the M6 routes), wants 200, decodes the
// body into out (numbers inside an `any` as json.Number) and returns it.
func (b *board) get(t *testing.T, p auth.Principal, path string, out any) []byte {
	t.Helper()
	mux := http.NewServeMux()
	asCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
	chain := httpx.NewChain(asCaller)
	store := db.NewStore(b.d.App)
	periodtable.NewHandler(periodtable.NewService(store, b.d.Clock)).Routes(mux, chain)
	farms.NewHandler(farms.NewService(store, b.d.Clock)).Routes(mux, chain)
	series.NewHandler(series.NewService(store, b.d.Clock)).Routes(mux, chain)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body.String())
	}
	body := rec.Body.Bytes()
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return body
}

// sectionOf is the id of section code of the farm with name key farmKey.
func (b *board) sectionOf(t *testing.T, farmKey, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := b.d.App.QueryRow(t.Context(), `select s.id from section s join farm f on f.id = s.farm_id
		where f.name_key = $1 and s.code = $2`, farmKey, code).Scan(&id); err != nil {
		t.Fatalf("section %s/%s: %v", farmKey, code, err)
	}
	return id
}

// feedTypeOf is the id of the feed type named name.
func (b *board) feedTypeOf(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := b.d.App.QueryRow(t.Context(), `select id from feed_type where name = $1`, name).Scan(&id); err != nil {
		t.Fatalf("feed type %s: %v", name, err)
	}
	return id
}

// bLabel, bGroup, bRow and bTable are the parts of a GET /api/table body
// the figures read (§7.4). bRow is also a /api/charts table row.
type bLabel struct {
	Label string `json:"label"`
}

type bGroup struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	EmptySince string `json:"emptySince"`
}

type bRow struct {
	Sapt    int                 `json:"sapt"`
	Date    string              `json:"date"`
	Label   string              `json:"label"`
	Farm    string              `json:"farm"`
	Cells   map[string]*num.Num `json:"cells"`
	Status  map[string]string   `json:"status"`
	Reasons map[string]string   `json:"reasons"`
	Days    []bRow              `json:"days"`
}

type bTable struct {
	Chips  []string `json:"chips"`
	Groups []bGroup `json:"groups"`
	Weeks  []bRow   `json:"weeks"`
	More   *bLabel  `json:"more"`
	Start  *bLabel  `json:"start"`
	Totals bRow     `json:"totals"`
	Notes  []string `json:"notes"`
}

// table is GET /api/table?query as p, and its body.
func (b *board) table(t *testing.T, p auth.Principal, query string) (bTable, []byte) {
	t.Helper()
	var tb bTable
	body := b.get(t, p, "/api/table?"+query, &tb)
	return tb, body
}

// bWeek is week sapt of tb.
func bWeek(t *testing.T, tb bTable, sapt int) bRow {
	t.Helper()
	for _, w := range tb.Weeks {
		if w.Sapt == sapt {
			return w
		}
	}
	t.Fatalf("the table has no SAPT %d", sapt)
	return bRow{}
}

// bDay is the day row date ("2026-11-11") of week w.
func bDay(t *testing.T, w bRow, date string) bRow {
	t.Helper()
	for _, d := range w.Days {
		if d.Date == date {
			return d
		}
	}
	t.Fatalf("SAPT %d has no day %s", w.Sapt, date)
	return bRow{}
}

// fig is r's cell key at places decimals, "null" for a null cell and
// "absent" when the row has no such key.
func fig(r bRow, key string, places int32) string {
	v, ok := r.Cells[key]
	switch {
	case !ok:
		return "absent"
	case v == nil:
		return "null"
	}
	return num.Round(v.Decimal(), places).StringFixed(places)
}

// figs puts fig(r, key, places) of each key in got under "label key".
func figs(got map[string]string, label string, r bRow, places int32, keys ...string) {
	for _, k := range keys {
		got[label+" "+k] = fig(r, k, places)
	}
}

// checkBoard fails with the difference between the board's figures and
// the computed ones.
func checkBoard(t *testing.T, want, got map[string]string) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("board figures (-board +computed):\n%s", diff)
	}
}

func TestBoardFiguresTables(t *testing.T) {
	b := newBoard(t)
	h := "view=farm&farmId=" + b.hirbovat.String()

	t.Run("Păsări Hîrbovăț", func(t *testing.T) {
		tb, _ := b.table(t, b.owner, h+"&tab=pasari")
		w59, w58 := bWeek(t, tb, 59), bWeek(t, tb, 58)
		got := map[string]string{}
		figs(got, "SAPT 59", w59, 0, "alive.F", "alive.M", "mortality.F", "mortality.M", "cull.F", "cull.M", "sold.F", "sold.M")
		figs(got, "SAPT 59", w59, 1, "cumPct.F", "cumPct.M")
		figs(got, "SAPT 58", w58, 0, "alive.F", "alive.M", "mortality.F", "mortality.M", "cull.F", "cull.M", "sold.F", "sold.M")
		figs(got, "SAPT 57", bWeek(t, tb, 57), 0, "mortality.F", "mortality.M")
		figs(got, "SAPT 56", bWeek(t, tb, 56), 0, "mortality.F", "mortality.M")
		figs(got, "11.11", bDay(t, w58, "2026-11-11"), 0, "mortality.F", "mortality.M", "cull.F", "cull.M")
		figs(got, "foot", tb.Totals, 0, "mortality.F", "mortality.M", "cull.F", "cull.M", "sold.F", "sold.M")
		got["chip eroare_sexare"] = fmt.Sprint(slices.Contains(tb.Chips, "eroare_sexare"))
		want := map[string]string{
			"SAPT 59 alive.F": "12561", "SAPT 59 alive.M": "794", "SAPT 59 mortality.F": "10", "SAPT 59 mortality.M": "0", "SAPT 59 cull.F": "0", "SAPT 59 cull.M": "0", "SAPT 59 sold.F": "2255", "SAPT 59 sold.M": "433", "SAPT 59 cumPct.F": "5.7", "SAPT 59 cumPct.M": "34.7",
			"SAPT 58 alive.F": "14826", "SAPT 58 alive.M": "1227", "SAPT 58 mortality.F": "36", "SAPT 58 mortality.M": "7", "SAPT 58 cull.F": "0", "SAPT 58 cull.M": "1", "SAPT 58 sold.F": "10546", "SAPT 58 sold.M": "749",
			"SAPT 57 mortality.F": "260", "SAPT 57 mortality.M": "34", "SAPT 56 mortality.F": "228", "SAPT 56 mortality.M": "35",
			"11.11 mortality.F": "14", "11.11 mortality.M": "0", "11.11 cull.F": "0", "11.11 cull.M": "1",
			"foot mortality.F": "534", "foot mortality.M": "76", "foot cull.F": "0", "foot cull.M": "1", "foot sold.F": "12801", "foot sold.M": "1182",
			"chip eroare_sexare": "false",
		}
		checkBoard(t, want, got)
	})

	t.Run("Păsări pe hale", func(t *testing.T) {
		tb, _ := b.table(t, b.owner, h+"&tab=pasari&detail=halls")
		w59, w58 := bWeek(t, tb, 59), bWeek(t, tb, 58)
		got := map[string]string{}
		figs(got, "SAPT 59", w59, 0, "alive.F@H5", "alive.M@H5", "mortality.F@H5", "mortality.M@H5", "alive.F@H6", "alive.M@H6", "mortality.F@H6", "mortality.M@H6", "sold.F@H6", "sold.M@H6")
		figs(got, "SAPT 59", w59, 1, "cumPct.F@H5", "cumPct.M@H5", "cumPct.F@H6", "cumPct.M@H6")
		figs(got, "SAPT 58", w58, 0, "alive.F@H5", "alive.M@H5", "mortality.F@H5", "mortality.M@H5", "cull.F@H5", "cull.M@H5", "alive.F@H7", "alive.M@H7", "mortality.F@H7", "mortality.M@H7", "sold.F@H7", "sold.M@H7")
		figs(got, "foot", tb.Totals, 0, "mortality.F@H5", "mortality.M@H5", "alive.F@H7", "alive.M@H7", "mortality.F@H7", "mortality.M@H7", "sold.F@H7", "sold.M@H7")
		got["SAPT 58 reason alive.F@H7"] = w58.Reasons["alive.F@H7"]
		got["SAPT 59 reason *@H7"] = w59.Reasons["*@H7"]
		for _, g := range tb.Groups {
			if g.ID == "vii@H7" {
				got["vii@H7 emptySince"] = g.EmptySince
			}
		}
		want := map[string]string{
			"SAPT 59 alive.F@H5": "8544", "SAPT 59 alive.M@H5": "665", "SAPT 59 mortality.F@H5": "6", "SAPT 59 mortality.M@H5": "0", "SAPT 59 alive.F@H6": "4017", "SAPT 59 alive.M@H6": "129", "SAPT 59 mortality.F@H6": "4", "SAPT 59 mortality.M@H6": "0", "SAPT 59 sold.F@H6": "2255", "SAPT 59 sold.M@H6": "433",
			"SAPT 59 cumPct.F@H5": "5.1", "SAPT 59 cumPct.M@H5": "33.2", "SAPT 59 cumPct.F@H6": "6.0", "SAPT 59 cumPct.M@H6": "32.5",
			"SAPT 58 alive.F@H5": "8550", "SAPT 58 alive.M@H5": "665", "SAPT 58 mortality.F@H5": "13", "SAPT 58 mortality.M@H5": "1", "SAPT 58 cull.F@H5": "0", "SAPT 58 cull.M@H5": "1", "SAPT 58 alive.F@H7": "null", "SAPT 58 alive.M@H7": "null", "SAPT 58 mortality.F@H7": "11", "SAPT 58 mortality.M@H7": "4", "SAPT 58 sold.F@H7": "8357", "SAPT 58 sold.M@H7": "639",
			"foot mortality.F@H5": "117", "foot mortality.M@H5": "21", "foot alive.F@H7": "null", "foot alive.M@H7": "null", "foot mortality.F@H7": "204", "foot mortality.M@H7": "32", "foot sold.F@H7": "8357", "foot sold.M@H7": "639",
			"SAPT 58 reason alive.F@H7": "empty_since:2026-11-14", "SAPT 59 reason *@H7": "empty_since:2026-11-14", "vii@H7 emptySince": "2026-11-14",
		}
		checkBoard(t, want, got)
	})

	t.Run("VO-7 H5", func(t *testing.T) {
		tb, _ := b.table(t, b.owner, "view=section&sectionId="+b.sectionOf(t, "hirbovat", "H5").String()+"&tab=pasari&period=weeks:8&count=8")
		got := map[string]string{}
		var sapts []int
		for _, w := range tb.Weeks {
			sapts = append(sapts, w.Sapt)
		}
		got["weeks"] = fmt.Sprint(sapts)
		figs(got, "SAPT 57", bWeek(t, tb, 57), 0, "alive.F", "alive.M", "mortality.F", "mortality.M")
		figs(got, "SAPT 57", bWeek(t, tb, 57), 1, "cumPct.F", "cumPct.M")
		figs(got, "SAPT 59", bWeek(t, tb, 59), 0, "alive.F", "alive.M", "mortality.F", "mortality.M")
		figs(got, "SAPT 59", bWeek(t, tb, 59), 1, "cumPct.F", "cumPct.M")
		want := map[string]string{
			"weeks": "[59 58 57 56 55 54 53 52]", "SAPT 57 alive.F": "8563", "SAPT 57 alive.M": "667", "SAPT 57 mortality.F": "47", "SAPT 57 mortality.M": "7", "SAPT 57 cumPct.F": "4.9", "SAPT 57 cumPct.M": "33.0", "SAPT 59 alive.F": "8544", "SAPT 59 alive.M": "665", "SAPT 59 mortality.F": "6", "SAPT 59 mortality.M": "0", "SAPT 59 cumPct.F": "5.1", "SAPT 59 cumPct.M": "33.2",
		}
		checkBoard(t, want, got)
	})

	t.Run("Hrană Hîrbovăț", func(t *testing.T) {
		tb, _ := b.table(t, b.owner, h+"&tab=hrana")
		breeder, cocosi := b.feedTypeOf(t, "Breeder 2").String(), b.feedTypeOf(t, "Cocoși").String()
		dB, sB, sC := "delivery.kg."+breeder, "stock.kg."+breeder, "stock.kg."+cocosi
		w59, w58, w57 := bWeek(t, tb, 59), bWeek(t, tb, 58), bWeek(t, tb, 57)
		d12 := bDay(t, w58, "2026-11-12")
		got := map[string]string{}
		figs(got, "SAPT 59", w59, 1, "feed.g.F", "feed.g.M", "feed.kg.F", "feed.kg.M", sB, sC)
		figs(got, "SAPT 59", w59, 0, "feed.g.guide.F", "feed.g.guide.M")
		figs(got, "17.11", bDay(t, w59, "2026-11-17"), 1, sB, sC)
		figs(got, "SAPT 58", w58, 1, "feed.g.F", "feed.g.M")
		figs(got, "SAPT 58", w58, 0, "feed.g.guide.F", "feed.g.guide.M", dB, "delivery.lei")
		figs(got, "12.11", d12, 0, dB, "delivery.lei")
		figs(got, "12.11", d12, 1, sB)
		got["12.11 reason delivery.lei"] = d12.Reasons["delivery.lei"]
		figs(got, "13.11", bDay(t, w58, "2026-11-13"), 0, dB, "delivery.lei")
		figs(got, "03.11", bDay(t, w57, "2026-11-03"), 1, "feed.g.F")
		figs(got, "SAPT 57", w57, 1, "feed.g.F")
		figs(got, "foot", tb.Totals, 1, "feed.g.F", "feed.g.M", "feed.kg.F", "feed.kg.M", sB, sC)
		figs(got, "foot", tb.Totals, 0, "feed.g.guide.F", "feed.g.guide.M", dB, "delivery.lei")
		got["lei note"] = fmt.Sprint(slices.Contains(tb.Notes, "Lei fără livrarea fără preț din 12.11 (9 000 kg)."))
		want := map[string]string{
			"SAPT 59 feed.g.F": "160.0", "SAPT 59 feed.g.M": "142.7", "SAPT 59 feed.kg.F": "4675.3", "SAPT 59 feed.kg.M": "329.7", "SAPT 59 " + sB: "31664.9", "SAPT 59 " + sC: "1781.0", "SAPT 59 feed.g.guide.F": "157", "SAPT 59 feed.g.guide.M": "156",
			"17.11 " + sB: "33968.1", "17.11 " + sC: "1935.7",
			"SAPT 58 feed.g.F": "155.9", "SAPT 58 feed.g.M": "142.2", "SAPT 58 feed.g.guide.F": "158", "SAPT 58 feed.g.guide.M": "155", "SAPT 58 " + dB: "34640", "SAPT 58 delivery.lei": "199000",
			"12.11 " + dB: "9000", "12.11 delivery.lei": "null", "12.11 " + sB: "21119.3", "12.11 reason delivery.lei": "unpriced",
			"13.11 " + dB: "25640", "13.11 delivery.lei": "199000",
			"03.11 feed.g.F": "161.2", "SAPT 57 feed.g.F": "130.5",
			"foot feed.g.F": "148.5", "foot feed.g.M": "141.3", "foot feed.kg.F": "78898.6", "foot feed.kg.M": "5996.6", "foot " + sB: "31664.9", "foot " + sC: "1781.0", "foot feed.g.guide.F": "158", "foot feed.g.guide.M": "154", "foot " + dB: "69100", "foot delivery.lei": "466100",
			"lei note": "true",
		}
		checkBoard(t, want, got)
	})

	t.Run("Hrană viewer", func(t *testing.T) {
		tb, body := b.table(t, b.viewer, h+"&tab=hrana")
		found, err := priceFields(body)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		got["price fields"] = strings.Join(found, ",")
		var ids []string
		for _, g := range tb.Groups {
			ids = append(ids, g.ID)
		}
		got["lei group"] = fmt.Sprint(slices.Contains(ids, "lei"))
		figs(got, "SAPT 59", bWeek(t, tb, 59), 1, "feed.g.F", "feed.kg.F")
		want := map[string]string{
			"price fields": "", "lei group": "false", "SAPT 59 feed.g.F": "160.0", "SAPT 59 feed.kg.F": "4675.3",
		}
		checkBoard(t, want, got)
	})

	t.Run("Producție Hîrbovăț", func(t *testing.T) {
		tb, _ := b.table(t, b.owner, h+"&tab=productie")
		w59, w58 := bWeek(t, tb, 59), bWeek(t, tb, 58)
		d18 := bDay(t, w59, "2026-11-18")
		got := map[string]string{}
		figs(got, "SAPT 59", w59, 0, "hens", "egg.total", "egg.inc", "egg.jos")
		figs(got, "SAPT 59", w59, 1, "egg.layPct", "egg.guide", "egg.diffPts", "egg.cat1Pct", "egg.cat2Pct", "egg.cat3Pct", "egg.incPct", "egg.josPct", "egg.weightG")
		got["SAPT 59 status egg.layPct"] = w59.Status["egg.layPct"]
		figs(got, "18.11", d18, 0, "hens", "egg.total")
		figs(got, "18.11", d18, 1, "egg.layPct", "egg.diffPts", "egg.cat1Pct", "egg.cat2Pct", "egg.cat3Pct", "egg.weightG")
		figs(got, "SAPT 58", w58, 0, "hens", "egg.total")
		figs(got, "SAPT 58", w58, 1, "egg.layPct", "egg.guide", "egg.diffPts", "egg.weightG")
		figs(got, "foot", tb.Totals, 0, "hens", "egg.total", "egg.inc", "egg.jos")
		figs(got, "foot", tb.Totals, 1, "egg.layPct", "egg.guide", "egg.diffPts", "egg.incPct", "egg.josPct", "egg.weightG")
		want := map[string]string{
			"SAPT 59 hens": "14826", "SAPT 59 egg.total": "11806", "SAPT 59 egg.inc": "10918", "SAPT 59 egg.jos": "311", "SAPT 59 egg.layPct": "40.4", "SAPT 59 egg.guide": "57.6", "SAPT 59 egg.diffPts": "-17.2", "SAPT 59 egg.cat1Pct": "0.3", "SAPT 59 egg.cat2Pct": "6.2", "SAPT 59 egg.cat3Pct": "1.1", "SAPT 59 egg.incPct": "92.5", "SAPT 59 egg.josPct": "2.6", "SAPT 59 egg.weightG": "66.1", "SAPT 59 status egg.layPct": "abatere",
			"18.11 hens": "14395", "18.11 egg.total": "5914", "18.11 egg.layPct": "41.1", "18.11 egg.diffPts": "-16.5", "18.11 egg.cat1Pct": "0.4", "18.11 egg.cat2Pct": "8.9", "18.11 egg.cat3Pct": "1.0", "18.11 egg.weightG": "66.4",
			"SAPT 58 hens": "25408", "SAPT 58 egg.total": "47512", "SAPT 58 egg.layPct": "30.4", "SAPT 58 egg.guide": "58.8", "SAPT 58 egg.diffPts": "-28.4", "SAPT 58 egg.weightG": "66.6",
			"foot hens": "25896", "foot egg.total": "226472", "foot egg.inc": "221189", "foot egg.jos": "8197", "foot egg.layPct": "41.6", "foot egg.guide": "59.9", "foot egg.diffPts": "-18.3", "foot egg.incPct": "97.7", "foot egg.josPct": "3.6", "foot egg.weightG": "67.1",
		}
		checkBoard(t, want, got)
	})

	t.Run("Greutate", func(t *testing.T) {
		got := map[string]string{}

		tb, _ := b.table(t, b.owner, h+"&tab=greutate")
		w58 := bWeek(t, tb, 58)
		figs(got, "Hîrbovăț SAPT 58", w58, 0, "weight.F", "weight.M", "weight.guide.F", "weight.unif.F", "weight.unif.M")
		figs(got, "Hîrbovăț SAPT 58", w58, 1, "weight.cv.F", "weight.cv.M")
		got["Hîrbovăț SAPT 58 reason weight.guide.F"] = w58.Reasons["weight.guide.F"]
		var ds []string
		for _, d := range w58.Days {
			ds = append(ds, d.Date)
		}
		got["Hîrbovăț SAPT 58 days"] = strings.Join(ds, ",")
		for _, k := range []int{56, 57, 59} {
			w := bWeek(t, tb, k)
			got[fmt.Sprintf("Hîrbovăț SAPT %d weight.F", k)] = fig(w, "weight.F", 0) + " " + w.Reasons["weight.F"]
		}

		tt, _ := b.table(t, b.owner, "view=farm&farmId="+b.telita.String()+"&tab=greutate")
		w21 := bWeek(t, tt, 21)
		figs(got, "Telița SAPT 21", w21, 1, "weight.F", "weight.diffPct.F", "weight.cv.F", "weight.unif.F")
		figs(got, "Telița SAPT 21", w21, 0, "weight.guide.F")
		got["Telița SAPT 21 status"] = w21.Status["weight.diffPct.F"]

		th, _ := b.table(t, b.owner, "view=section&sectionId="+b.sectionOf(t, "telita", "H1").String()+"&tab=greutate")
		h21 := bWeek(t, th, 21)
		figs(got, "H1 SAPT 21", h21, 0, "weight.F", "weight.guide.F")
		figs(got, "H1 SAPT 21", h21, 1, "weight.diffPct.F")
		got["H1 SAPT 21 status"] = h21.Status["weight.diffPct.F"]

		want := map[string]string{
			"Hîrbovăț SAPT 58 weight.F": "3960", "Hîrbovăț SAPT 58 weight.M": "4870", "Hîrbovăț SAPT 58 weight.guide.F": "null", "Hîrbovăț SAPT 58 weight.unif.F": "79", "Hîrbovăț SAPT 58 weight.unif.M": "74", "Hîrbovăț SAPT 58 weight.cv.F": "8.1", "Hîrbovăț SAPT 58 weight.cv.M": "9.4", "Hîrbovăț SAPT 58 reason weight.guide.F": "no_guide", "Hîrbovăț SAPT 58 days": "2026-11-10",
			"Hîrbovăț SAPT 56 weight.F": "null no_weighing", "Hîrbovăț SAPT 57 weight.F": "null no_weighing", "Hîrbovăț SAPT 59 weight.F": "null no_weighing",
			"Telița SAPT 21 weight.F": "2530.7", "Telița SAPT 21 weight.diffPct.F": "6.8", "Telița SAPT 21 weight.cv.F": "7.8", "Telița SAPT 21 weight.unif.F": "80.0", "Telița SAPT 21 weight.guide.F": "2370", "Telița SAPT 21 status": "abatere",
			"H1 SAPT 21 weight.F": "2553", "H1 SAPT 21 weight.guide.F": "2370", "H1 SAPT 21 weight.diffPct.F": "7.7", "H1 SAPT 21 status": "abatere",
		}
		checkBoard(t, want, got)
	})
}
