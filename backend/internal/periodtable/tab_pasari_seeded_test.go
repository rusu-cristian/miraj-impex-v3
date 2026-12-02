package periodtable

import (
	"context"
	"strings"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Păsări tab on the seed (T4 criteria 3–6): the S4 Păsări board, Păsări
// pe hale, VO-7 and the S3 series figures (plan Assumptions, with the lead's
// correction: series ♀ deaths 2 225, Mortalitate 2 221).

// pasari builds the Păsări table of q as the owner sees it.
func (s *seededViews) pasari(q TableQuery) TableResponse {
	s.t.Helper()
	q.Tab = tabPasari
	resp, err := Build(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: true})
	if err != nil {
		s.t.Fatalf("Build(%+v): %v", q, err)
	}
	return resp
}

// pasariCells is c[key] as text: % cumulat at one decimal (the board),
// counts as they are, "null" for a null cell and "absent" when the key is
// missing.
func pasariCells(c Cells, keys ...string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		v, ok := c[k]
		switch {
		case !ok:
			out = append(out, k+"=absent")
		case v == nil:
			out = append(out, k+"=null")
		case strings.HasPrefix(k, "cumPct"):
			out = append(out, k+"="+num.Round(v.Decimal(), 1).StringFixed(1))
		default:
			out = append(out, k+"="+v.String())
		}
	}
	return out
}

// pasariKeys are the farm group's keys, suffixed.
func pasariKeys(suffix string) []string {
	keys := []string{KeyAliveF, KeyAliveM, KeyMortalityF, KeyMortalityM, KeyCumPctF, KeyCumPctM, KeyCullF, KeyCullM, KeySoldF, KeySoldM}
	for i := range keys {
		keys[i] += suffix
	}
	return keys
}

// figures is the expected cells of pasariKeys, in order; "" skips a key.
func pasariWant(suffix string, values ...string) []string {
	var out []string
	for i, k := range pasariKeys(suffix) {
		if i < len(values) && values[i] != "" {
			out = append(out, k+"="+values[i])
		}
	}
	return out
}

func pasariGot(c Cells, suffix string, values ...string) []string {
	var keys []string
	for i, k := range pasariKeys(suffix) {
		if i < len(values) && values[i] != "" {
			keys = append(keys, k)
		}
	}
	return pasariCells(c, keys...)
}

// TestPasariSeededFarm (criterion 3): Hîrbovăț, owner, period=cycle, page 1
// (SAPT 56–59), against the S4 Păsări board.
func TestPasariSeededFarm(t *testing.T) {
	s := newSeededViews(t)
	resp := s.pasari(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat")})

	diff(t, "chips (the seed has no sexing error)", []string{"mortalitate", "sacrificare", "transfer", "vanzare", "hrana", "cantarire", "oua"}, resp.Chips)
	diff(t, "groups", []string{"vii", "mortalitate", "cumPct", "sacrificare", "transfer", "vanzare"}, groupIDs(resp.Groups))
	diff(t, "notes", []string{messages.NotePasari(), messages.NoteCullsSeparate()}, resp.Notes)
	if resp.NoGuide {
		t.Error("noGuide: Hîrbovăț has a guide")
	}

	for _, c := range []struct {
		sapt   int
		values []string
	}{
		{59, []string{"12561", "794", "10", "0", "5.7", "34.7", "0", "0", "2255", "433"}},
		{58, []string{"14826", "1227", "36", "7", "", "", "0", "1", "10546", "749"}},
		{57, []string{"", "", "260", "34"}},
		{56, []string{"", "", "228", "35"}},
	} {
		w := weekOf(t, resp, c.sapt)
		diff(t, "SAPT "+itoa(c.sapt), pasariWant("", c.values...), pasariGot(w.Cells, "", c.values...))
		if w.Reasons != nil {
			t.Errorf("SAPT %d reasons %v", c.sapt, w.Reasons)
		}
	}
	w59 := weekOf(t, resp, 59)
	// 5,66 % against the guide's 7,25 at SAPT 59; ♂ has no guide.
	diff(t, "SAPT 59 status", map[string]string{"cumPct.F": "in_norma"}, w59.Status)
	if st := dayOf(t, w59, 18).Status; st["cumPct.F"] != "in_norma" {
		t.Errorf("18.11 status %v", st)
	}
	d11 := dayOf(t, weekOf(t, resp, 58), 11)
	diff(t, "11.11", []string{"mortality.F=14", "mortality.M=0", "cull.F=0", "cull.M=1"},
		pasariCells(d11.Cells, KeyMortalityF, KeyMortalityM, KeyCullF, KeyCullM))

	foot := []string{"12561", "794", "534", "76", "5.7", "34.7", "0", "1", "12801", "1182"}
	diff(t, "foot", pasariWant("", foot...), pasariGot(resp.Totals.Cells, "", foot...))
	if resp.Totals.Label != "Total SAPT 56–59" {
		t.Errorf("totals label %q", resp.Totals.Label)
	}
	// The foot's % cumulat is 18.11's: 5,66 % against SAPT 59's 7,25.
	diff(t, "foot status", map[string]string{"cumPct.F": "in_norma"}, resp.Totals.Status)
	// Mortalitate + Sacrificare = Rezumat's Morți (goldens 20 and 24).
	rez, err := Build(context.Background(), s.d.App, Input{
		Query: TableQuery{View: "farm", FarmID: s.id("farm:hirbovat")}, Today: testdb.Today, Now: testdb.Now(), Prices: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, rows := range [][2]Cells{{weekOf(t, rez, 58).Cells, weekOf(t, resp, 58).Cells}, {rez.Totals.Cells, resp.Totals.Cells}} {
		for _, sex := range []string{"F", "M"} {
			deaths := rows[0]["deaths."+sex].Decimal()
			sum := rows[1]["mortality."+sex].Decimal().Add(rows[1]["cull."+sex].Decimal())
			if !deaths.Equal(sum) {
				t.Errorf("%s: Morți %s ≠ Mortalitate + Sacrificare %s", sex, deaths, sum)
			}
		}
	}

	// types names the chips shown; vii always.
	resp = s.pasari(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Types: []string{"vanzare", "oua"}})
	diff(t, "types=vanzare,oua groups", []string{"vii", "vanzare"}, groupIDs(resp.Groups))
}

// TestPasariSeededHalls (criterion 4): Păsări pe hale and VO-7's H5.
func TestPasariSeededHalls(t *testing.T) {
	s := newSeededViews(t)
	resp := s.pasari(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Detail: "halls"})

	var h7 []string
	for _, g := range resp.Groups {
		if g.Label == "H7" {
			since := "-"
			if g.EmptySince != nil {
				since = g.EmptySince.String()
			}
			h7 = append(h7, g.ID+" "+since)
		}
	}
	diff(t, "H7 groups", []string{"vii@H7 2026-11-14", "mortalitate@H7 2026-11-14", "cumPct@H7 2026-11-14",
		"sacrificare@H7 2026-11-14", "transfer@H7 2026-11-14", "vanzare@H7 2026-11-14"}, h7)

	w59, w58 := weekOf(t, resp, 59), weekOf(t, resp, 58)
	for _, c := range []struct {
		what   string
		row    Cells
		suffix string
		values []string
	}{
		{"H5 SAPT 59", w59.Cells, "@H5", []string{"8544", "665", "6", "0", "5.1", "33.2"}},
		{"H5 SAPT 58", w58.Cells, "@H5", []string{"8550", "665", "13", "1", "", "", "0", "1"}},
		{"H5 foot", resp.Totals.Cells, "@H5", []string{"", "", "117", "21"}},
		{"H6 SAPT 59", w59.Cells, "@H6", []string{"4017", "129", "4", "0", "6.0", "32.5", "", "", "2255", "433"}},
		{"H7 SAPT 58", w58.Cells, "@H7", []string{"null", "null", "11", "4", "null", "null", "", "", "8357", "639"}},
		{"H7 foot", resp.Totals.Cells, "@H7", []string{"null", "null", "204", "32", "", "", "", "", "8357", "639"}},
	} {
		diff(t, c.what, pasariWant(c.suffix, c.values...), pasariGot(c.row, c.suffix, c.values...))
	}
	for _, k := range []string{"alive.F@H7", "alive.M@H7", "cumPct.F@H7", "cumPct.M@H7"} {
		if w58.Reasons[k] != "empty_since:2026-11-14" || resp.Totals.Reasons[k] != "empty_since:2026-11-14" {
			t.Errorf("reasons[%s]: SAPT 58 %q, foot %q", k, w58.Reasons[k], resp.Totals.Reasons[k])
		}
	}
	if _, ok := w58.Status["cumPct.F@H7"]; ok {
		t.Error("SAPT 58 H7 has a % cumulat status after it emptied")
	}
	if w59.Reasons["*@H7"] != "empty_since:2026-11-14" {
		t.Errorf("SAPT 59 reasons %v", w59.Reasons)
	}
	for k := range w59.Cells {
		if len(k) > 3 && k[len(k)-3:] == "@H7" {
			t.Errorf("SAPT 59 has cell %s for the emptied H7", k)
		}
	}

	resp = s.pasari(TableQuery{View: "farm", FarmID: s.id("farm:hirbovat"), Detail: "sections"})
	var codes []string
	for _, g := range resp.Groups {
		if g.ID != GroupAlive && len(g.ID) > len(GroupAlive) && g.ID[:len(GroupAlive)+1] == GroupAlive+"@" {
			codes = append(codes, g.Label)
		}
	}
	diff(t, "six compartments", []string{"H5.1", "H5.2", "H6.1", "H6.2", "H7.1", "H7.2"}, codes)
	if w := weekOf(t, resp, 59); pasariCells(w.Cells, "alive.F@H5.1")[0] != "alive.F@H5.1=4263" {
		t.Errorf("H5.1 SAPT 59 %v", pasariCells(w.Cells, "alive.F@H5.1"))
	}
}

// TestPasariSeededSection (criterion 5): VO-7, H5 with period=weeks:8.
func TestPasariSeededSection(t *testing.T) {
	s := newSeededViews(t)
	resp := s.pasari(TableQuery{View: "section", SectionID: s.id("section:H5"), Period: Period{Kind: "weeks", Weeks: 8}, Count: 8})
	var sapts []int
	for _, w := range resp.Weeks {
		sapts = append(sapts, w.Sapt)
	}
	diff(t, "weeks", []int{59, 58, 57, 56, 55, 54, 53, 52}, sapts)
	v := []string{"8563", "667", "47", "7", "4.9", "33.0"}
	diff(t, "SAPT 57", pasariWant("", v...), pasariGot(weekOf(t, resp, 57).Cells, "", v...))
	v = []string{"8544", "665", "6", "0", "5.1", "33.2"}
	diff(t, "SAPT 59", pasariWant("", v...), pasariGot(weekOf(t, resp, 59).Cells, "", v...))
	diff(t, "notes", []string{messages.NotePasari(), messages.NoteCullsSeparate()}, resp.Notes)
}

// TestPasariSeededSeries (criterion 6): Seria 2026 and Seria 2025 (S3).
func TestPasariSeededSeries(t *testing.T) {
	s := newSeededViews(t)
	series := TableQuery{View: "series", SeriesID: s.id("series:Seria 2026")}
	resp := s.pasari(series)
	diff(t, "groups (no transfer)", []string{"vii", "mortalitate", "cumPct", "sacrificare", "eroare_sexare", "populare", "vanzare"}, groupIDs(resp.Groups))
	diff(t, "notes", []string{messages.NotePasariSeries(), messages.NoteCullsSeparate()}, resp.Notes)
	w := weekOf(t, resp, 59)
	v := []string{"12561", "794", "", "", "7.9", "36.7"}
	diff(t, "SAPT 59", pasariWant("", v...), pasariGot(w.Cells, "", v...))
	if w.Farm != "Hîrbovăț" || w.Status != nil {
		t.Errorf("SAPT 59 farm %q, status %v (no guide on the series view)", w.Farm, w.Status)
	}

	series.Before, series.FromSapt = intp(56), intp(1)
	resp = s.pasari(series)
	if len(resp.Weeks) != 55 || resp.Totals.Label != "Total SAPT 1–59" {
		t.Errorf("%d weeks, totals %q", len(resp.Weeks), resp.Totals.Label)
	}
	w20, w21 := weekOf(t, resp, 20), weekOf(t, resp, 21)
	if w20.Farm != "Telița · Hîrbovăț" || w21.Farm != "Telița · Hîrbovăț" {
		t.Errorf("farm column SAPT 20 %q, 21 %q", w20.Farm, w21.Farm)
	}
	diff(t, "SAPT 21", []string{"alive.F=26877", "alive.M=2961"}, pasariCells(w21.Cells, KeyAliveF, KeyAliveM))
	// The foot over the whole series: fromSapt=1 without before loads
	// SAPT 1–59 in one page. Telița's real sexing errors (♂ −1 net) make the
	// eroare_sexare group of the series (D45).
	series.Before = nil
	resp = s.pasari(series)
	if resp.Totals.Label != "Total SAPT 1–59" || len(resp.Weeks) != 59 {
		t.Fatalf("%d weeks, totals %q", len(resp.Weeks), resp.Totals.Label)
	}
	diff(t, "sexing SAPT 1–59", []string{"sexing.F=0", "sexing.M=-1"}, pasariCells(resp.Totals.Cells, KeySexingF, KeySexingM))
	diff(t, "foot SAPT 1–59", []string{"mortality.F=2221", "mortality.M=1284", "cull.F=4", "cull.M=3",
		"placed.F=28080", "placed.M=3510", "sold.F=12801", "sold.M=1182", "cumPct.F=7.9", "cumPct.M=36.7"},
		pasariCells(resp.Totals.Cells, KeyMortalityF, KeyMortalityM, KeyCullF, KeyCullM, KeyPlacedF, KeyPlacedM, KeySoldF, KeySoldM, KeyCumPctF, KeyCumPctM))

	// Seria 2025: the past cycle without a flock count, mortality only.
	resp = s.pasari(TableQuery{View: "series", SeriesID: s.id("series:Seria 2025")})
	diff(t, "Seria 2025 groups", []string{"mortalitate", "cumPct"}, groupIDs(resp.Groups))
	var sapts []int
	for _, w := range resp.Weeks {
		sapts = append(sapts, w.Sapt)
		if w.Cells[KeyCumPctF] != nil || w.Reasons[KeyCumPctF] != ReasonNoFlockCount || w.Reasons[KeyCumPctM] != ReasonNoFlockCount {
			t.Errorf("Seria 2025 SAPT %d %% cumulat %v, reasons %v", w.Sapt, w.Cells[KeyCumPctF], w.Reasons)
		}
	}
	diff(t, "Seria 2025 weeks", []int{65, 64, 63, 62}, sapts)

	// Over the whole cycle (SAPT 23–65): the register's deaths without the
	// emptying. eggs-hirbovat-prev-daily.json sums to ♀ 6 948 · ♂ 1 505 (plan
	// Assumptions), but its 3 negative ♂ cells (−75, −6, −10: birds moved in)
	// are not imported (SPEC §10.3, Q-T4-1), so ♂ is 1 596.
	resp = s.pasari(TableQuery{View: "series", SeriesID: s.id("series:Seria 2025"), FromSapt: intp(23)})
	if resp.Totals.Label != "Total SAPT 23–65" {
		t.Errorf("Seria 2025 totals %q", resp.Totals.Label)
	}
	diff(t, "Seria 2025 foot", []string{"mortality.F=6948", "mortality.M=1596"}, pasariCells(resp.Totals.Cells, KeyMortalityF, KeyMortalityM))
}
