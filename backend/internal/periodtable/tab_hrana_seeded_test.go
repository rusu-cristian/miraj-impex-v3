package periodtable

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The Hrană tab on the seed (plan M6 T5 criteria 3–5): the S4 Hrană board's
// figures at Hîrbovăț, Seria 2026, owner, period=cycle, page 1 (SAPT 56–59).

func (s *seededViews) hrana(q TableQuery, prices bool) TableResponse {
	s.t.Helper()
	q.Tab = tabHrana
	resp, err := Build(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms, Prices: prices})
	if err != nil {
		s.t.Fatalf("Build(%+v): %v", q, err)
	}
	return resp
}

// leafByLabel is the id of the leaf of group id labelled label.
func leafByLabel(t *testing.T, resp TableResponse, group, label string) string {
	t.Helper()
	for _, g := range resp.Groups {
		if g.ID != group {
			continue
		}
		for _, l := range g.Leaves {
			if l.Label == label {
				return l.ID
			}
		}
	}
	t.Fatalf("no leaf %q in group %s", label, group)
	return ""
}

// rounded is c's keys rounded to places as text ("null", "absent").
func rounded(c Cells, places int32, keys ...string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		v, ok := c[k]
		switch {
		case !ok:
			out = append(out, "absent")
		case v == nil:
			out = append(out, "null")
		default:
			out = append(out, num.Round(v.Decimal(), places).StringFixed(places))
		}
	}
	return out
}

func TestHranaSeededHirbovat(t *testing.T) {
	s := newSeededViews(t)
	farm := TableQuery{View: "farm", FarmID: s.id("farm:hirbovat")}
	resp := s.hrana(farm, true)

	var heads []string
	for _, g := range resp.Groups {
		var leaves []string
		for _, l := range g.Leaves {
			label := l.Label
			if l.Sex != "" {
				label += " " + string(l.Sex)
			}
			leaves = append(leaves, label)
		}
		heads = append(heads, g.ID+" "+g.Label+": "+strings.Join(leaves, " | "))
	}
	diff(t, "groups", []string{
		"gPasare Hrană · g/pasăre: ♀ efectiv | ♀ ghid | ♂ efectiv | ♂ ghid",
		"hranaKg Hrană · kg: ♀ | ♂",
		"livrari Livrări kg: Breeder 2 F | Cocoși M",
		"lei Lei: ",
		"stoc Stoc kg: Breeder 2 F | Cocoși M",
	}, heads)
	delB := leafByLabel(t, resp, GroupDeliveries, "Breeder 2")
	stB, stC := leafByLabel(t, resp, GroupStock, "Breeder 2"), leafByLabel(t, resp, GroupStock, "Cocoși")

	g := func(c Cells) []string { return rounded(c, 1, KeyFeedGF, KeyFeedGM) }
	guide := func(c Cells) []string { return rounded(c, 0, KeyFeedGGuideF, KeyFeedGGuideM) }
	kg := func(c Cells) []string { return rounded(c, 1, KeyFeedKgF, KeyFeedKgM) }
	stock := func(c Cells) []string { return rounded(c, 1, stB, stC) }
	lei := func(c Cells) []string { return rounded(c, 0, delB, KeyDeliveryLei) }

	w59, w58, w57 := weekOf(t, resp, 59), weekOf(t, resp, 58), weekOf(t, resp, 57)
	diff(t, "SAPT 59 g", []string{"160.0", "142.7"}, g(w59.Cells))
	diff(t, "SAPT 59 guide", []string{"157", "156"}, guide(w59.Cells))
	diff(t, "SAPT 59 kg", []string{"4675.3", "329.7"}, kg(w59.Cells))
	diff(t, "SAPT 59 stock (golden 27)", []string{"31664.9", "1781.0"}, stock(w59.Cells))
	diff(t, "SAPT 59 status", map[string]string{KeyFeedGF: "in_norma", KeyFeedGM: "in_norma"}, w59.Status)
	diff(t, "17.11 stock", []string{"33968.1", "1935.7"}, stock(dayOf(t, w59, 17).Cells))

	diff(t, "SAPT 58 g (golden 21)", []string{"155.9", "142.2"}, g(w58.Cells))
	diff(t, "SAPT 58 guide", []string{"158", "155"}, guide(w58.Cells))
	diff(t, "SAPT 58 Livrări, lei", []string{"34640", "199000"}, lei(w58.Cells))
	d12 := dayOf(t, w58, 12)
	diff(t, "12.11 Livrări, lei", []string{"9000", "null"}, lei(d12.Cells))
	diff(t, "12.11 lei reason", ReasonUnpriced, d12.Reasons[KeyDeliveryLei])
	diff(t, "12.11 stock (M4 stockAfter)", "21119.3", stock(d12.Cells)[0])
	diff(t, "13.11 Livrări, lei", []string{"25640", "199000"}, lei(dayOf(t, w58, 13).Cells))

	diff(t, "03.11 g (register)", "161.2", g(dayOf(t, w57, 3).Cells)[0])
	diff(t, "SAPT 57 g", "130.5", g(w57.Cells)[0])

	diff(t, "foot g", []string{"148.5", "141.3"}, g(resp.Totals.Cells))
	diff(t, "foot guide", []string{"158", "154"}, guide(resp.Totals.Cells))
	diff(t, "foot kg", []string{"78898.6", "5996.6"}, kg(resp.Totals.Cells))
	diff(t, "foot Livrări, lei", []string{"69100", "466100"}, lei(resp.Totals.Cells))
	diff(t, "foot stock", []string{"31664.9", "1781.0"}, stock(resp.Totals.Cells))

	consum := s.consum(TableQuery{View: "report-feed", FarmID: farm.FarmID})
	diff(t, "notes", append([]string{
		"g/pasăre: zi = g din registru (media pe păsări a secțiunilor hrănite); săptămână și perioadă = kg ÷ zile-pasăre hrănite. Stoc la sfârșitul zilei, al săptămânii.",
		"Lei fără livrarea fără preț din 12.11 (9 000 kg).",
	}, consum.Notes[1:]...), resp.Notes)
	if len(consum.Notes) != 2 {
		t.Errorf("Consum notes %q, want its foot note and one D163 line", consum.Notes)
	}

	t.Run("viewer", func(t *testing.T) {
		viewer := s.hrana(farm, false)
		noPrices(t, viewer)
		diff(t, "viewer", withoutLei(t, resp), asJSON(t, viewer))
	})

	t.Run("agrees with Consum over the cycle", func(t *testing.T) {
		q := farm
		q.FromSapt = intp(20)
		hr := s.hrana(q, true)
		cq := TableQuery{View: "report-feed", FarmID: farm.FarmID, FromSapt: intp(20)}
		cs := s.consum(cq)
		keys := []string{KeyFeedGF, KeyFeedGM, KeyFeedGGuideF, KeyFeedGGuideM}
		if len(hr.Weeks) != 40 || len(cs.Weeks) != 40 {
			t.Fatalf("weeks %d, Consum %d, want 40", len(hr.Weeks), len(cs.Weeks))
		}
		for i, w := range hr.Weeks {
			diff(t, w.Label, cellsOf(cs.Weeks[i].Cells, keys...), cellsOf(w.Cells, keys...))
			for j, d := range w.Days {
				diff(t, d.Date.String(), cellsOf(cs.Weeks[i].Days[j].Cells, keys...), cellsOf(d.Cells, keys...))
			}
		}
	})

	t.Run("detail=sections", func(t *testing.T) {
		q := farm
		q.Detail = "sections"
		det := s.hrana(q, true)
		var ids []string
		for _, g := range det.Groups[5:] {
			ids = append(ids, g.ID)
		}
		diff(t, "detail groups", []string{
			"gPasare@H5.1", "hranaKg@H5.1", "gPasare@H5.2", "hranaKg@H5.2", "gPasare@H6.1", "hranaKg@H6.1",
			"gPasare@H6.2", "hranaKg@H6.2", "gPasare@H7.1", "hranaKg@H7.1", "gPasare@H7.2", "hranaKg@H7.2",
		}, ids)
		for k := range det.Totals.Cells {
			if strings.Contains(k, "@") && !strings.HasPrefix(k, "feed.") {
				t.Errorf("detail key %s", k)
			}
		}
	})

	t.Run("section view", func(t *testing.T) {
		sec := s.hrana(TableQuery{View: "section", SectionID: s.id("section:H5")}, true)
		var ids []string
		for _, g := range sec.Groups {
			ids = append(ids, g.ID)
		}
		diff(t, "groups", []string{GroupFeedG, GroupFeedKg}, ids)
		if slices.ContainsFunc(sec.Notes, func(n string) bool { return strings.HasPrefix(n, "Lei") }) {
			t.Errorf("section notes %q", sec.Notes)
		}
	})
}

func (s *seededViews) consum(q TableQuery) TableResponse {
	s.t.Helper()
	resp, err := Build(context.Background(), s.d.App, Input{Query: q, Today: testdb.Today, Now: testdb.Now(), Farms: calc.AllFarms})
	if err != nil {
		s.t.Fatalf("Consum: %v", err)
	}
	return resp
}

// TestHranaSeededTelita (T5 criterion 5): Telița's closed growth cycle has
// its stock columns to its last day, 28.02.2026; the viewer has no lei.
func TestHranaSeededTelita(t *testing.T) {
	s := newSeededViews(t)
	farm := TableQuery{View: "farm", FarmID: s.id("farm:telita")}
	owner := s.hrana(farm, true)
	var stock []string
	for _, g := range owner.Groups {
		if g.ID == GroupStock {
			for _, l := range g.Leaves {
				stock = append(stock, l.ID)
			}
		}
	}
	if len(stock) == 0 {
		t.Fatal("no Stoc group")
	}
	last := owner.Weeks[0].Days[len(owner.Weeks[0].Days)-1]
	if want := timex.MustDay(2026, time.February, 28); last.Date != want {
		t.Errorf("last day %s, want %s", last.Date, want)
	}
	for _, k := range stock {
		if v, ok := last.Cells[k]; !ok || v == nil {
			t.Errorf("28.02 %s = %v", k, v)
		}
		if !owner.Totals.Cells[k].Decimal().Equal(last.Cells[k].Decimal()) {
			t.Errorf("foot %s %v, 28.02 %v", k, owner.Totals.Cells[k], last.Cells[k])
		}
	}
	noPrices(t, s.hrana(farm, false))
}
