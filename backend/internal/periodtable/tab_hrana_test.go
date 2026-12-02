package periodtable

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Hrană tab (plan M6 T5) on newFeedFarm (reportfeed_test.go) with
// deliveries: SAPT 26 is 10–16.11, SAPT 27 17–18.11.
//
//	Breeder F (both sexes): 12.11 900 kg unpriced; 13.11 1 000 kg, 5 000 lei.
//	Cocoși F (♂): 13.11 200 kg unpriced (a mixed day: lei 5 000); 16.11
//	100 kg unpriced (an unpriced-only day: lei null, "unpriced").
type hranaFarm struct {
	*farmT
	breeder, cocosi uuid.UUID
}

func newHranaFarm(t *testing.T) *hranaFarm {
	t.Helper()
	f := &hranaFarm{farmT: newFeedFarm(t)}
	if err := f.d.App.QueryRow(context.Background(), `select id from feed_type where name_key = 'breeder f'`).Scan(&f.breeder); err != nil {
		t.Fatal(err)
	}
	f.cocosi = f.id(`insert into feed_type (name, name_key, for_sex) values ('Cocoși F', 'cocosi f', 'M')`)
	add := func(typ uuid.UUID, on timex.Day, kg string, lei string) {
		e := f.entry("delivery")
		if lei == "" {
			f.exec(`insert into feed_delivery (entry_id, farm_id, feed_type_id, date, qty_kg) values ($1, $2, $3, $4, $5::numeric)`,
				e, f.farm, typ, on, kg)
			return
		}
		f.exec(`insert into feed_delivery (entry_id, farm_id, feed_type_id, date, qty_kg, price_per_kg, total_lei, price_input, priced_at)
			values ($1, $2, $3, $4, $5::numeric, $6::numeric / $5::numeric, $6::numeric, 'total', now())`, e, f.farm, typ, on, kg, lei)
	}
	add(f.breeder, day(time.November, 12), "900", "")
	add(f.breeder, day(time.November, 13), "1000", "5000")
	add(f.cocosi, day(time.November, 13), "200", "")
	add(f.cocosi, day(time.November, 16), "100", "")
	return f
}

func (f *hranaFarm) hrana(q TableQuery, prices bool) TableResponse {
	f.t.Helper()
	if q.View == "" {
		q.View, q.FarmID = "farm", &f.farm
	}
	q.Tab = tabHrana
	resp, err := Build(context.Background(), f.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: prices})
	if err != nil {
		f.t.Fatalf("Build(%+v): %v", q, err)
	}
	return resp
}

func leafHeads(resp TableResponse) []string {
	var out []string
	for _, g := range resp.Groups {
		var leaves []string
		for _, l := range g.Leaves {
			leaves = append(leaves, strings.Join(slices.DeleteFunc([]string{l.ID, l.Label, l.Kind, string(l.Sex)}, func(s string) bool { return s == "" }), " "))
		}
		out = append(out, g.ID+" "+g.Label+" "+g.Record+": "+strings.Join(leaves, " | "))
	}
	return out
}

func TestHranaFarm(t *testing.T) {
	f := newHranaFarm(t)
	b, c := f.breeder.String(), f.cocosi.String()
	resp := f.hrana(TableQuery{}, true)

	diff(t, "groups", []string{
		"gPasare Hrană · g/pasăre hrana: feed.g.F ♀ efectiv rate | feed.g.guide.F ♀ ghid guide | feed.g.M ♂ efectiv rate | feed.g.guide.M ♂ ghid guide",
		"hranaKg Hrană · kg hrana: feed.kg.F ♀ count | feed.kg.M ♂ count",
		"livrari Livrări kg hrana: delivery.kg." + b + " Breeder F count | delivery.kg." + c + " Cocoși F count M",
		"lei Lei hrana: delivery.lei count",
		"stoc Stoc kg hrana: stock.kg." + b + " Breeder F level | stock.kg." + c + " Cocoși F level M",
	}, leafHeads(resp))

	stock := func(typ uuid.UUID, on timex.Day) string {
		t.Helper()
		rows, err := calc.StockAt(context.Background(), f.d.App, f.farm, on)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.FeedTypeID == typ {
				return r.Kg.String()
			}
		}
		return "0"
	}
	farmCells := func(c Cells) []string {
		return cellsOf(c, "delivery.kg."+b, "delivery.kg."+f.cocosi.String(), KeyDeliveryLei, "stock.kg."+b, "stock.kg."+f.cocosi.String())
	}
	line := func(on timex.Day) []string {
		return []string{"delivery.kg." + b + "=", "delivery.kg." + c + "=", "delivery.lei=", "stock.kg." + b + "=" + stock(f.breeder, on), "stock.kg." + c + "=" + stock(f.cocosi, on)}
	}
	want := func(on timex.Day, kgB, kgC, lei string) []string {
		l := line(on)
		l[0] += kgB
		l[1] += kgC
		l[2] += lei
		return l
	}

	w26 := weekOf(t, resp, 26)
	diff(t, "12.11: one unpriced delivery", want(day(time.November, 12), "900", "0", "null"), farmCells(dayOf(t, w26, 12).Cells))
	diff(t, "12.11 reasons", map[string]string{KeyDeliveryLei: ReasonUnpriced}, dayOf(t, w26, 12).Reasons)
	diff(t, "13.11: priced + unpriced", want(day(time.November, 13), "1000", "200", "5000"), farmCells(dayOf(t, w26, 13).Cells))
	diff(t, "14.11: no delivery", want(day(time.November, 14), "0", "0", "0"), farmCells(dayOf(t, w26, 14).Cells))
	diff(t, "16.11: unpriced only", want(day(time.November, 16), "0", "100", "null"), farmCells(dayOf(t, w26, 16).Cells))
	diff(t, "SAPT 26: priced Σ", want(day(time.November, 16), "1900", "300", "5000"), farmCells(w26.Cells))
	diff(t, "SAPT 27", want(testdb.Today, "0", "0", "0"), farmCells(weekOf(t, resp, 27).Cells))
	diff(t, "totals", want(testdb.Today, "1900", "300", "5000"), farmCells(resp.Totals.Cells))
	if stock(f.cocosi, day(time.November, 16)) != "300" {
		t.Errorf("Cocoși F stock 16.11 = %s, want 300", stock(f.cocosi, day(time.November, 16)))
	}

	diff(t, "notes", []string{
		"g/pasăre: zi = g din registru (media pe păsări a secțiunilor hrănite); săptămână și perioadă = kg ÷ zile-pasăre hrănite. Stoc la sfârșitul zilei, al săptămânii.",
		"Lei fără cele 3 livrări fără preț (1 200 kg).",
		// The D163 line, as Consum writes it (TestHranaMatchesConsum).
		"♀ 6 kg/compartiment în registru (g × păsări ≈ 10 kg): SAPT 25: H5 03.11–04.11.",
	}, resp.Notes)

	t.Run("one unpriced delivery on the loaded days", func(t *testing.T) {
		one := f.hrana(TableQuery{Sapt: intp(26), Period: Period{Kind: "interval", From: day(time.November, 10), To: day(time.November, 12)}}, true)
		diff(t, "lei note", "Lei fără livrarea fără preț din 12.11 (900 kg).", one.Notes[1])
	})
	t.Run("load more: a page without deliveries keeps the period's columns", func(t *testing.T) {
		older := f.hrana(TableQuery{Before: intp(26)}, true)
		if got := leafHeads(older); len(got) != 5 || !strings.HasPrefix(got[2], "livrari") {
			t.Fatalf("groups %v", got)
		}
		diff(t, "SAPT 25", []string{"delivery.kg." + b + "=0", "delivery.kg." + c + "=0", "delivery.lei=0"},
			farmCells(weekOf(t, older, 25).Cells)[:3])
		// The notes cover every loaded week (SAPT 25–27): the lei note stays.
		diff(t, "notes", resp.Notes, older.Notes)
	})
}

// TestHranaMatchesConsum: the Hrană farm rows' g, kg, guide and g status are
// Consum's farm rows' (S11, the same rules: day g from the register, week g
// = kg ÷ fed bird-days), on every day, week and the totals; its D163 line too.
func TestHranaMatchesConsum(t *testing.T) {
	f := newHranaFarm(t)
	for _, q := range []TableQuery{{}, {Before: intp(24)}, {Count: 20}} {
		hr := f.hrana(q, true)
		cs := f.consum(q)
		keys := []string{KeyFeedGF, KeyFeedGM, KeyFeedGGuideF, KeyFeedGGuideM}
		pick := func(c Cells, st map[string]string) []string {
			return append(cellsOf(c, keys...), "status "+st[KeyFeedGF]+" "+st[KeyFeedGM])
		}
		if len(hr.Weeks) != len(cs.Weeks) {
			t.Fatalf("%+v: %d weeks, Consum %d", q, len(hr.Weeks), len(cs.Weeks))
		}
		for i, w := range hr.Weeks {
			diff(t, w.Label, pick(cs.Weeks[i].Cells, cs.Weeks[i].Status), pick(w.Cells, w.Status))
			for j, d := range w.Days {
				diff(t, d.Date.String(), pick(cs.Weeks[i].Days[j].Cells, cs.Weeks[i].Days[j].Status), pick(d.Cells, d.Status))
			}
		}
		diff(t, "totals", pick(cs.Totals.Cells, cs.Totals.Status), pick(hr.Totals.Cells, hr.Totals.Status))
		// Consum's notes are its foot note, then the D163 lines; Hrană's the g
		// note, the lei note (when the loaded days have an unpriced delivery),
		// then the D163 lines.
		hrD163 := slices.DeleteFunc(slices.Clone(hr.Notes[1:]), func(n string) bool { return strings.HasPrefix(n, "Lei fără") })
		diff(t, "D163", cs.Notes[1:], hrD163)
	}
}

// TestHranaViewer (D5, D200, Q18): the viewer's response is the owner's
// without the lei group, the lei note and any delivery.lei key; no price key
// exists anywhere in it.
func TestHranaViewer(t *testing.T) {
	f := newHranaFarm(t)
	for _, q := range []TableQuery{{}, {Detail: "halls"}, {Grain: "week"}, {Before: intp(26)}} {
		owner, viewer := f.hrana(q, true), f.hrana(q, false)
		noPrices(t, viewer)
		diff(t, "viewer", withoutLei(t, owner), asJSON(t, viewer))
	}
}

// noPrices fails when resp has a lei or price key, group, leaf or note
// (plan M6-D5: "lei", "price", "delivery.lei", "pricePer").
func noPrices(t *testing.T, resp TableResponse) {
	t.Helper()
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"lei"`, `delivery.lei`, `price`, `pricePer`, `"Lei"`, `Lei fără`} {
		if strings.Contains(string(b), bad) {
			t.Errorf("viewer response has %s", bad)
		}
	}
}

// withoutLei is resp as JSON with no lei group, lei note or delivery.lei
// cell or reason; asJSON is resp as JSON.
func withoutLei(t *testing.T, resp TableResponse) any {
	t.Helper()
	out := asJSON(t, resp).(map[string]any)
	out["groups"] = slices.DeleteFunc(out["groups"].([]any), func(g any) bool { return g.(map[string]any)["id"] == GroupLei })
	out["notes"] = slices.DeleteFunc(out["notes"].([]any), func(n any) bool { return strings.HasPrefix(n.(string), "Lei fără") })
	strip := func(row map[string]any) {
		delete(row["cells"].(map[string]any), KeyDeliveryLei)
		if r, ok := row["reasons"].(map[string]any); ok {
			if delete(r, KeyDeliveryLei); len(r) == 0 {
				delete(row, "reasons")
			}
		}
	}
	for _, w := range out["weeks"].([]any) {
		strip(w.(map[string]any))
		days, _ := w.(map[string]any)["days"].([]any)
		for _, d := range days {
			strip(d.(map[string]any))
		}
	}
	strip(out["totals"].(map[string]any))
	return out
}

func asJSON(t *testing.T, resp TableResponse) any {
	t.Helper()
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestHranaScopes (D7, T5 criterion 4): detail groups and the section and
// series views have g/pasăre and kg only; Livrări, lei and Stoc are the
// farm's.
func TestHranaScopes(t *testing.T) {
	f := newHranaFarm(t)
	farmOnly := func(t *testing.T, resp TableResponse, wantGroups []string) {
		t.Helper()
		var ids []string
		for _, g := range resp.Groups {
			ids = append(ids, g.ID)
		}
		diff(t, "groups", wantGroups, ids)
		for _, w := range resp.Weeks {
			for k := range w.Cells {
				if strings.Contains(k, "@") && !strings.HasPrefix(k, "feed.") {
					t.Errorf("%s: detail key %s", w.Label, k)
				}
			}
		}
	}
	t.Run("detail=sections", func(t *testing.T) {
		resp := f.hrana(TableQuery{Detail: "sections"}, true)
		farmOnly(t, resp, []string{"gPasare", "hranaKg", "livrari", "lei", "stoc",
			"gPasare@H5.1", "hranaKg@H5.1", "gPasare@H5.2", "hranaKg@H5.2",
			"gPasare@H7.1", "hranaKg@H7.1", "gPasare@H7.2", "hranaKg@H7.2"})
		w := weekOf(t, resp, 26)
		diff(t, "H5.1 SAPT 26", []string{"feed.kg.F@H5.1=70", "feed.kg.M@H5.1=8.4"}, cellsOf(w.Cells, "feed.kg.F@H5.1", "feed.kg.M@H5.1"))
		// H7 is empty since 14.11: SAPT 27 has no H7.1 cells.
		diff(t, "H7.1 SAPT 27", "empty_since:2026-11-14", weekOf(t, resp, 27).Reasons["*@H7.1"])
	})
	t.Run("section view", func(t *testing.T) {
		resp := f.hrana(TableQuery{View: "section", SectionID: ptr(f.sec["H5"])}, true)
		farmOnly(t, resp, []string{"gPasare", "hranaKg"})
		for _, k := range []string{KeyDeliveryLei, "delivery.kg." + f.breeder.String(), "stock.kg." + f.breeder.String()} {
			if _, ok := resp.Totals.Cells[k]; ok {
				t.Errorf("section totals have %s", k)
			}
		}
		// H5's own D163 rows; no lei note.
		diff(t, "notes", 2, len(resp.Notes))
		h7 := f.hrana(TableQuery{View: "section", SectionID: ptr(f.sec["H7"])}, true)
		diff(t, "H7 notes", 1, len(h7.Notes))
	})
	t.Run("series view", func(t *testing.T) {
		resp := f.hrana(TableQuery{View: "series", SeriesID: &f.series}, true)
		farmOnly(t, resp, []string{"gPasare", "hranaKg"})
		diff(t, "no guide leaves", 2, len(resp.Groups[0].Leaves))
	})
	t.Run("types without hrana", func(t *testing.T) {
		resp := f.hrana(TableQuery{Types: []string{ChipSale}}, true)
		diff(t, "groups", 0, len(resp.Groups))
		diff(t, "notes", 1, len(resp.Notes)) // the g note only
	})
}

// TestHranaMissing: a day with birds and no ration has g and kg null with
// "missing"; with no guide the guide leaves are left out.
func TestHranaMissing(t *testing.T) {
	f := newHranaFarm(t)
	f.exec(`update feed_allocation set deleted_at = now() where farm_id = $1 and date = '2026-11-18'`, f.farm)
	f.exec(`update cycle set guide_id = null where id = $1`, f.cycle)
	resp := f.hrana(TableQuery{}, true)
	if resp.Groups[0].ID != GroupFeedG || len(resp.Groups[0].Leaves) != 2 || !resp.NoGuide {
		t.Errorf("g group without a guide = %+v, noGuide %v", resp.Groups[0], resp.NoGuide)
	}
	d := dayOf(t, weekOf(t, resp, 27), 18)
	diff(t, "18.11", []string{"feed.g.F=null", "feed.g.M=null", "feed.kg.F=null", "feed.kg.M=null"},
		cellsOf(d.Cells, KeyFeedGF, KeyFeedGM, KeyFeedKgF, KeyFeedKgM))
	for _, k := range []string{KeyFeedGF, KeyFeedGM, KeyFeedKgF, KeyFeedKgM} {
		if d.Reasons[k] != ReasonMissing {
			t.Errorf("18.11 reason %s = %q", k, d.Reasons[k])
		}
	}
	// Without a guide Build reads no settings; the D163 note reads them.
	diff(t, "D163 note", "♀ 6 kg/compartiment în registru (g × păsări ≈ 10 kg): SAPT 25: H5 03.11–04.11.", resp.Notes[len(resp.Notes)-1])
}

// TestHranaStatements (D6): the Hrană farm page adds the deliveries and the
// stock series to the table page's reads; the section and series views, a
// page without the hrana groups and every tab without a pageReader add none.
func TestHranaStatements(t *testing.T) {
	f := newHranaFarm(t)
	pool, st := tracedPool(t, f.d)
	run := func(t *testing.T, q TableQuery, want ...string) {
		t.Helper()
		if q.View == "" {
			q.View, q.FarmID = "farm", &f.farm
		}
		if q.Tab == "" {
			q.Tab = tabHrana
		}
		if _, err := Build(context.Background(), pool, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true}); err != nil {
			t.Fatal(err)
		}
		if got := st.take(); !slices.Equal(got, want) {
			t.Errorf("statements %q, want %q", got, want)
		}
	}
	page := []string{"CalcFarmCycles", "PeriodTableDays", "CalcGuideWeeks", "CalcSettings"}
	t.Run("farm", func(t *testing.T) {
		run(t, TableQuery{}, append(page, "TablesFeedDeliveries", "CalcStockSeries")...)
	})
	t.Run("farm, detail=sections", func(t *testing.T) {
		run(t, TableQuery{Detail: "sections", Before: intp(26)}, append(page, "TablesFeedDeliveries", "CalcStockSeries")...)
	})
	t.Run("types without hrana", func(t *testing.T) {
		run(t, TableQuery{Types: []string{ChipSale}}, page...)
	})
	for _, tab := range []string{tabRezumat, tabDoubleName} {
		t.Run(tab+" (no pageReader)", func(t *testing.T) {
			run(t, TableQuery{Tab: tab}, page...)
		})
	}
	t.Run("section", func(t *testing.T) {
		run(t, TableQuery{View: "section", SectionID: ptr(f.sec["H7"])}, append([]string{"PeriodTableSection"}, page...)...)
	})
	t.Run("series", func(t *testing.T) {
		run(t, TableQuery{View: "series", SeriesID: &f.series}, "PeriodTableSeries", "PeriodTableDays")
	})
	t.Run("no guide: the D163 note reads the settings", func(t *testing.T) {
		f.exec(`update cycle set guide_id = null where id = $1`, f.cycle)
		run(t, TableQuery{}, "CalcFarmCycles", "PeriodTableDays", "TablesFeedDeliveries", "CalcStockSeries", "CalcSettings")
		run(t, TableQuery{View: "section", SectionID: ptr(f.sec["H7"])}, "PeriodTableSection", "CalcFarmCycles", "PeriodTableDays")
	})
}

// TestHranaReadError: a failed read is Build's error, not an empty column.
func TestHranaReadError(t *testing.T) {
	f := newHranaFarm(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pg := tabPage{c: tabCtx{view: viewFarm, chips: []string{ChipFeed}}, farmID: f.farm,
		period: calc.ResolvedPeriod{From: day(time.October, 8), To: testdb.Today},
		loaded: calc.PageLoaded{From: day(time.November, 10), To: testdb.Today}}
	if _, err := (hranaTab{}).forPage(ctx, f.d.App, pg); err == nil {
		t.Error("forPage on a cancelled context: no error")
	}
	if _, err := readFarmFeed(ctx, f.d.App, f.farm, pg.period, pg.loaded); err == nil {
		t.Error("readFarmFeed on a cancelled context: no error")
	}
}
