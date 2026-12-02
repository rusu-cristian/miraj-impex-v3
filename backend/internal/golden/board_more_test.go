package golden_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
)

// The board-figure suite, part 2 (plan M6 T13 criterion 5): the S3 series
// table and panels, the S4 charts and their Stats, and the Hîrbovăț
// Jurnal, through the HTTP handlers (board_test.go).

// bPoint, bSeries, bChart and bCharts are the parts of a GET /api/charts
// body the figures read (§7.4b). Guide stays raw: absent (no guide line)
// and null (no figure in the guide) are different.
type bPoint struct {
	Sapt  int             `json:"sapt"`
	Date  string          `json:"date"`
	Value *num.Num        `json:"value"`
	Guide json.RawMessage `json:"guide"`
}

type bSeries struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Points []bPoint `json:"points"`
}

type bChart struct {
	ID           string    `json:"id"`
	NoGuide      bool      `json:"noGuide"`
	PartialGuide bool      `json:"partialGuide"`
	Series       []bSeries `json:"series"`
	Table        []bRow    `json:"table"`
}

type bCharts struct {
	Scope  bLabel           `json:"scope"`
	Charts []bChart         `json:"charts"`
	Stats  []map[string]any `json:"stats"`
}

// charts is GET /api/charts?query as p.
func (b *board) charts(t *testing.T, p auth.Principal, query string) bCharts {
	t.Helper()
	var c bCharts
	b.get(t, p, "/api/charts?"+query, &c)
	return c
}

func bChartOf(t *testing.T, c bCharts, id string) bChart {
	t.Helper()
	for _, ch := range c.Charts {
		if ch.ID == id {
			return ch
		}
	}
	t.Fatalf("no chart %s", id)
	return bChart{}
}

func bSeriesOf(t *testing.T, c bChart, id string) []bPoint {
	t.Helper()
	for _, s := range c.Series {
		if s.ID == id {
			return s.Points
		}
	}
	t.Fatalf("chart %s has no series %s", c.ID, id)
	return nil
}

// bAt is the point of week sapt (axis sapt).
func bAt(t *testing.T, pts []bPoint, sapt int) bPoint {
	t.Helper()
	for _, p := range pts {
		if p.Sapt == sapt {
			return p
		}
	}
	t.Fatalf("no point at SAPT %d", sapt)
	return bPoint{}
}

// bChartRow is the screen-reader table row of week sapt.
func bChartRow(t *testing.T, c bChart, sapt int) bRow {
	t.Helper()
	for _, r := range c.Table {
		if r.Sapt == sapt {
			return r
		}
	}
	t.Fatalf("chart %s has no table row at SAPT %d", c.ID, sapt)
	return bRow{}
}

// pointFig is p's value at places decimals, "null" without one.
func pointFig(p bPoint, places int32) string {
	if p.Value == nil {
		return "null"
	}
	return num.Round(p.Value.Decimal(), places).StringFixed(places)
}

// guideFig is p's guide at places decimals, "null" or "absent".
func guideFig(p bPoint, places int32) string {
	switch string(p.Guide) {
	case "":
		return "absent"
	case "null":
		return "null"
	}
	d, err := decimal.NewFromString(string(p.Guide))
	if err != nil {
		return "bad " + string(p.Guide)
	}
	return num.Round(d, places).StringFixed(places)
}

// jsonFig walks v (decoded with UseNumber) along the object keys of path
// and writes a number at places decimals, a string as it is, "null" for
// null and "absent" for a missing key.
func jsonFig(v any, places int32, path ...string) string {
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return "absent"
		}
		v, ok = m[k]
		if !ok {
			return "absent"
		}
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		d, err := decimal.NewFromString(x.String())
		if err != nil {
			return "bad " + x.String()
		}
		return num.Round(d, places).StringFixed(places)
	}
	return fmt.Sprintf("%v", v)
}

// pair is jsonFig of v's "F" and "M" under path, as "F · M".
func pair(v any, places int32, path ...string) string {
	return jsonFig(v, places, append(path, "F")...) + " · " + jsonFig(v, places, append(path, "M")...)
}

// statByID is the stat id of a charts response.
func statByID(t *testing.T, stats []map[string]any, id string) map[string]any {
	t.Helper()
	for _, s := range stats {
		if s["id"] == id {
			return s
		}
	}
	t.Fatalf("no stat %s", id)
	return nil
}

// panelStat is the stat id of farm's panel on a series page body.
func panelStat(t *testing.T, page map[string]any, farm, id string) map[string]any {
	t.Helper()
	panels, _ := page["farms"].([]any)
	for _, p := range panels {
		pm, _ := p.(map[string]any)
		if jsonFig(pm, 0, "farm", "name") != farm {
			continue
		}
		stats, _ := pm["stats"].([]any)
		for _, s := range stats {
			if sm, ok := s.(map[string]any); ok && sm["id"] == id {
				return sm
			}
		}
	}
	t.Fatalf("the series page has no stat %s on %s", id, farm)
	return nil
}

// bJournalRow and bJournal are the parts of a GET /api/farms/{id}/journal
// body the figures read (§7.5).
type bJournalRow struct {
	Date    string  `json:"date"`
	At      *string `json:"at"`
	Kind    string  `json:"kind"`
	Author  *string `json:"author"`
	Summary string  `json:"summary"`
	Figures struct {
		F *int `json:"F"`
		M *int `json:"M"`
	} `json:"figures"`
	Corrected *struct {
		By string `json:"by"`
		At string `json:"at"`
	} `json:"corrected"`
}

type bJournal struct {
	Rows       []bJournalRow `json:"rows"`
	NextCursor *string       `json:"nextCursor"`
}

// jline is a Jurnal row as "date HH:MM summary" (local time of `at`).
func jline(r bJournalRow) string {
	hm := "--:--"
	if r.At != nil && len(*r.At) >= 16 {
		hm = (*r.At)[11:16]
	}
	return r.Date + " " + hm + " " + r.Summary
}

// jfigs is a Jurnal row's ♀ · ♂ figures, "absent" for a sex without rows.
func jfigs(r bJournalRow) string {
	s := func(p *int) string {
		if p == nil {
			return "absent"
		}
		return strconv.Itoa(*p)
	}
	return s(r.Figures.F) + " · " + s(r.Figures.M)
}

func labelOf(l *bLabel) string {
	if l == nil {
		return "null"
	}
	return l.Label
}

func TestBoardFiguresMore(t *testing.T) {
	b := newBoard(t)
	h := "view=farm&farmId=" + b.hirbovat.String()
	s26 := "view=series&seriesId=" + b.seria2026.String()

	t.Run("series table (S3)", func(t *testing.T) {
		got := map[string]string{}
		tb, _ := b.table(t, b.owner, s26+"&tab=pasari")
		w59 := bWeek(t, tb, 59)
		got["SAPT 59 farm"] = w59.Farm
		got["more"] = labelOf(tb.More)
		figs(got, "SAPT 59", w59, 0, "alive.F", "alive.M")
		figs(got, "SAPT 59", w59, 1, "cumPct.F", "cumPct.M")

		all, _ := b.table(t, b.owner, s26+"&tab=pasari&fromSapt=1")
		got["all weeks"] = strconv.Itoa(len(all.Weeks))
		got["all start"] = labelOf(all.Start)
		got["all foot label"] = all.Totals.Label
		got["SAPT 20 farm"] = bWeek(t, all, 20).Farm
		got["SAPT 21 farm"] = bWeek(t, all, 21).Farm
		figs(got, "SAPT 21", bWeek(t, all, 21), 0, "alive.F", "alive.M")
		figs(got, "all foot", all.Totals, 0, "mortality.F", "mortality.M", "cull.F", "cull.M", "placed.F", "placed.M", "sold.F", "sold.M")
		figs(got, "all foot", all.Totals, 1, "cumPct.F", "cumPct.M")

		s25, _ := b.table(t, b.owner, "view=series&seriesId="+b.seria2025.String()+"&tab=pasari")
		got["Seria 2025 more"] = labelOf(s25.More)

		want := map[string]string{
			"SAPT 59 farm": "Hîrbovăț", "more": "Încarcă încă 4 săptămâni · SAPT 56–59 · 4 din 59", "SAPT 59 alive.F": "12561", "SAPT 59 alive.M": "794", "SAPT 59 cumPct.F": "7.9", "SAPT 59 cumPct.M": "36.7",
			"all weeks": "59", "all start": "Începutul seriei · SAPT 1", "all foot label": "Total SAPT 1–59", "SAPT 20 farm": "Telița · Hîrbovăț", "SAPT 21 farm": "Telița · Hîrbovăț", "SAPT 21 alive.F": "26877", "SAPT 21 alive.M": "2961",
			"all foot mortality.F": "2221", "all foot mortality.M": "1284", "all foot cull.F": "4", "all foot cull.M": "3", "all foot placed.F": "28080", "all foot placed.M": "3510", "all foot sold.F": "12801", "all foot sold.M": "1182", "all foot cumPct.F": "7.9", "all foot cumPct.M": "36.7",
			"Seria 2025 more": "Încarcă încă 4 săptămâni · SAPT 62–65 · 4 din 43",
		}
		checkBoard(t, want, got)
	})

	t.Run("charts (S4)", func(t *testing.T) {
		got := map[string]string{}

		ps := b.charts(t, b.owner, h+"&tab=pasari")
		cum := bChartOf(t, ps, "cumMortality")
		cf, cm := bSeriesOf(t, cum, "F"), bSeriesOf(t, cum, "M")
		got["cum F 58"] = pointFig(bAt(t, cf, 58), 2)
		got["cum F 59"] = pointFig(bAt(t, cf, 59), 2)
		got["cum M 59"] = pointFig(bAt(t, cm, 59), 2)
		for _, k := range []int{20, 21, 22, 23, 59} {
			got[fmt.Sprintf("cum guide F %d", k)] = guideFig(bAt(t, cf, k), 2)
		}
		got["cum partialGuide"] = strconv.FormatBool(cum.PartialGuide)
		alive := bChartOf(t, ps, "alive")
		for _, k := range []int{20, 21, 56} {
			figs(got, fmt.Sprintf("alive SAPT %d", k), bChartRow(t, alive, k), 0, "F", "M")
		}
		cu := statByID(t, ps.Stats, "culls")
		got["culls"] = pair(cu, 0)
		reasons, _ := cu["byReason"].([]any)
		for _, r := range reasons {
			got["culls "+jsonFig(r, 0, "reason")] = pair(r, 0)
		}
		got["sold"] = pair(statByID(t, ps.Stats, "sold"), 0)
		tr := statByID(t, ps.Stats, "transfers")
		got["transfers in"] = pair(tr, 0, "in")
		got["transfers out"] = pair(tr, 0, "out")

		hr := b.charts(t, b.owner, h+"&tab=hrana")
		fg := bChartOf(t, hr, "feedG")
		gf, gm := bSeriesOf(t, fg, "F"), bSeriesOf(t, fg, "M")
		got["feedG F 20"] = pointFig(bAt(t, gf, 20), 1)
		got["feedG M 20"] = pointFig(bAt(t, gm, 20), 1)
		got["feedG guide F 20"] = guideFig(bAt(t, gf, 20), 0)
		got["feedG F 59"] = pointFig(bAt(t, gf, 59), 1)
		got["feedG M 59"] = pointFig(bAt(t, gm, 59), 1)
		got["feedG guide F 59"] = guideFig(bAt(t, gf, 59), 0)
		got["feedG guide M 59"] = guideFig(bAt(t, gm, 59), 0)

		pr := b.charts(t, b.owner, h+"&tab=productie")
		lay := bSeriesOf(t, bChartOf(t, pr, "lay"), "F")
		got["lay 59"] = pointFig(bAt(t, lay, 59), 1)
		got["lay guide 59"] = guideFig(bAt(t, lay, 59), 1)
		got["lay 30"] = pointFig(bAt(t, lay, 30), 1)
		ew := bSeriesOf(t, bChartOf(t, pr, "eggWeight"), "F")
		got["eggWeight 58"] = pointFig(bAt(t, ew, 58), 1)
		got["eggWeight 59"] = pointFig(bAt(t, ew, 59), 1)
		got["eggWeight guide 59"] = guideFig(bAt(t, ew, 59), 1)
		inc := bSeriesOf(t, bChartOf(t, pr, "incPct"), "F")
		for _, k := range []int{56, 57, 58, 59} {
			got[fmt.Sprintf("incPct %d", k)] = pointFig(bAt(t, inc, k), 1)
		}

		se := b.charts(t, b.owner, s26+"&tab=pasari")
		scum := bChartOf(t, se, "cumMortality")
		got["series cum F 59"] = pointFig(bAt(t, bSeriesOf(t, scum, "F"), 59), 2)
		got["series cum M 59"] = pointFig(bAt(t, bSeriesOf(t, scum, "M"), 59), 2)
		got["series deaths"] = pair(statByID(t, se.Stats, "cumMortality"), 0, "deaths")
		got["series scope"] = se.Scope.Label

		tg := b.charts(t, b.owner, "view=farm&farmId="+b.telita.String()+"&tab=greutate")
		wf := bSeriesOf(t, bChartOf(t, tg, "weight"), "F")
		if len(wf) == 0 {
			t.Fatal("Telița weight has no point")
		}
		got["Telița weight points"] = strconv.Itoa(len(wf))
		got["Telița weight last"] = pointFig(wf[len(wf)-1], 1)
		got["Telița weight last guide"] = guideFig(wf[len(wf)-1], 0)

		want := map[string]string{
			"cum F 58": "5.62", "cum F 59": "5.66", "cum M 59": "34.66", "cum guide F 20": "null", "cum guide F 21": "null", "cum guide F 22": "null", "cum guide F 23": "0.25", "cum guide F 59": "7.25", "cum partialGuide": "true",
			"alive SAPT 20 F": "0", "alive SAPT 20 M": "3024", "alive SAPT 21 F": "26877", "alive SAPT 21 M": "2961", "alive SAPT 56 F": "25668", "alive SAPT 56 M": "2018",
			"culls": "4 · 3", "culls boala": "2 · 2", "culls schiopatare": "1 · 1", "culls altul": "1 · 0", "sold": "12801 · 1182", "transfers in": "26883 · 3024", "transfers out": "0 · 0",
			"feedG F 20": "null", "feedG M 20": "98.0", "feedG guide F 20": "103", "feedG F 59": "160.0", "feedG M 59": "142.7", "feedG guide F 59": "157", "feedG guide M 59": "156",
			"lay 59": "40.4", "lay guide 59": "57.6", "lay 30": "90.3", "eggWeight 58": "66.6", "eggWeight 59": "66.1", "eggWeight guide 59": "null", "incPct 56": "98.3", "incPct 57": "98.7", "incPct 58": "96.3", "incPct 59": "92.5",
			"series cum F 59": "7.92", "series cum M 59": "36.67", "series deaths": "2225 · 1287", "series scope": "Total serie",
			"Telița weight points": "20", "Telița weight last": "2530.7", "Telița weight last guide": "2370",
		}
		checkBoard(t, want, got)
	})

	t.Run("series page panels (S3)", func(t *testing.T) {
		got := map[string]string{}

		var p26, p25 map[string]any
		b.get(t, b.owner, "/api/series/"+b.seria2026.String()+"/page", &p26)
		b.get(t, b.owner, "/api/series/"+b.seria2025.String()+"/page", &p25)

		c := panelStat(t, p26, "Telița", "consumption")
		got["Telița consumption kg"] = pair(c, 0, "kg")
		got["Telița consumption days"] = jsonFig(c, 0, "days")
		got["Telița consumption g"] = pair(c, 1, "g")
		got["Telița consumption guide"] = pair(c, 0, "guide")

		w := panelStat(t, p26, "Telița", "weighings")
		got["Telița weighings latest"] = jsonFig(w, 1, "latest", "F") + " vs " + jsonFig(w, 0, "latest", "guideF") + " " + jsonFig(w, 1, "latest", "diffPctF") + "% " + jsonFig(w, 0, "latest", "status")

		got["Hîrbovăț eggs"] = jsonFig(panelStat(t, p26, "Hîrbovăț", "eggs"), 0, "total")

		e := panelStat(t, p25, "Hîrbovăț", "eggs")
		got["Seria 2025 eggs"] = jsonFig(e, 0, "total") + " / " + jsonFig(e, 0, "days")
		i := panelStat(t, p25, "Hîrbovăț", "incPct")
		got["Seria 2025 incPct"] = jsonFig(i, 1, "pct") + " (" + jsonFig(i, 0, "eggs") + ")"
		ew := panelStat(t, p25, "Hîrbovăț", "eggWeight")
		got["Seria 2025 eggWeight"] = jsonFig(ew, 1, "g") + " SAPT " + jsonFig(ew, 0, "sapt")
		got["Seria 2025 deaths"] = pair(panelStat(t, p25, "Hîrbovăț", "deaths"), 0)

		want := map[string]string{
			"Telița consumption kg": "231420 · 33036", "Telița consumption days": "143", "Telița consumption g": "8413.9 · 10154.4", "Telița consumption guide": "8937 · 10800",
			"Telița weighings latest": "2530.7 vs 2370 6.8% abatere", "Hîrbovăț eggs": "5073155",
			"Seria 2025 eggs": "4606935 / 300", "Seria 2025 incPct": "94.9 (4371341)", "Seria 2025 eggWeight": "69.9 SAPT 65", "Seria 2025 deaths": "6948 · 1596",
		}
		checkBoard(t, want, got)
	})

	t.Run("Jurnal Hîrbovăț (S4)", func(t *testing.T) {
		path := "/api/farms/" + b.hirbovat.String() + "/journal"
		got := map[string]string{}

		var j bJournal
		b.get(t, b.owner, path, &j)
		var lines []string
		for _, r := range j.Rows {
			lines = append(lines, jline(r))
		}
		wantLines := []string{
			"2026-11-18 13:16 Vânzare · H6.1, H6.2",
			"2026-11-18 08:44 Hrană zilnică · 8 din 8 rânduri · 2 457,9 kg",
			"2026-11-18 08:27 Ouă · H5, H6 · 5 914 ouă",
			"2026-11-18 08:15 Mortalitate · 4 secțiuni",
			"2026-11-17 11:42 Vânzare · H6.2",
			"2026-11-17 08:36 Hrană zilnică · 8 din 8 rânduri · 2 547,1 kg",
			"2026-11-17 08:19 Ouă · H5, H6 · 5 892 de ouă",
			"2026-11-17 08:07 Mortalitate · 4 secțiuni",
			"2026-11-16 13:25 Vânzare · H6.2",
			"2026-11-16 08:41 Hrană zilnică · 8 din 8 rânduri · 2 684,4 kg",
			"2026-11-16 08:25 Ouă · H5, H6 · 5 848 de ouă",
			"2026-11-16 08:12 Mortalitate · 4 secțiuni",
			"2026-11-15 12:08 Vânzare · H6.2",
			"2026-11-14 13:34 Vânzare · H7.1, H7.2",
			"2026-11-14 12:17 Vânzare · H6.2",
		}
		if diff := cmp.Diff(wantLines, lines); diff != "" {
			t.Errorf("Jurnal page 1 (-board +computed):\n%s", diff)
		}

		got["page 1 nextCursor"] = strconv.FormatBool(j.NextCursor != nil)
		if len(j.Rows) == 15 {
			got["18.11 sale"] = jfigs(j.Rows[0])
			got["18.11 mortality"] = jfigs(j.Rows[3])
			got["17.11 sale"] = jfigs(j.Rows[4])
			got["17.11 mortality"] = jfigs(j.Rows[7])
			got["17.11 corrected"] = "none"
			if c := j.Rows[7].Corrected; c != nil {
				got["17.11 corrected"] = c.By + " " + c.At
			}
		}

		var v1 bJournal
		body := b.get(t, b.viewer, path+"?types=mortalitate,sacrificare,vanzare", &v1)
		found, err := priceFields(body)
		if err != nil {
			t.Fatal(err)
		}
		got["types price fields"] = strings.Join(found, ",")
		sales, mortality := 0, 0
		for _, r := range v1.Rows {
			if r.Kind == "sale" {
				sales++
			}
			if r.Kind == "daily" && strings.HasPrefix(r.Summary, "Mortalitate") {
				mortality++
			}
		}
		got["types rows"] = strconv.Itoa(len(v1.Rows))
		got["types sales"] = strconv.Itoa(sales)
		got["types mortality"] = strconv.Itoa(mortality)
		got["types nextCursor"] = strconv.FormatBool(v1.NextCursor != nil)

		if v1.NextCursor != nil {
			var v2 bJournal
			b.get(t, b.viewer, path+"?types=mortalitate,sacrificare,vanzare&cursor="+url.QueryEscape(*v1.NextCursor), &v2)
			if len(v2.Rows) > 0 {
				r := v2.Rows[0]
				author := "null"
				if r.Author != nil {
					author = *r.Author
				}
				got["page 2 first"] = r.Date + " " + author + " " + r.Summary + " " + jfigs(r)
			}
		}

		want := map[string]string{
			"page 1 nextCursor": "true", "18.11 sale": "-1831 · -289", "18.11 mortality": "-3 · 0", "17.11 sale": "-424 · -144", "17.11 mortality": "-7 · 0", "17.11 corrected": "Ion Rusu 2026-11-18T10:12:00+02:00",
			"types price fields": "", "types rows": "10", "types sales": "7", "types mortality": "3", "types nextCursor": "true",
			"page 2 first": "2026-11-11 Dr. Ceban Sacrificare · H5.2 absent · -1",
		}
		checkBoard(t, want, got)
	})
}
