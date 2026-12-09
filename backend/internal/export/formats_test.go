package export

import (
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
)

// builderLeafIDs is every leaf id the periodtable group builders emit
// (groups.go, tab_pasari.go, tab_hrana.go, tab_greutate.go, tab_productie.go),
// with the per feed type ids as prefix + a uuid. Keep it in step when a
// builder gains a leaf: the test below is what notices an unformatted one.
var builderLeafIDs = []string{
	"alive.F", "alive.M", "deaths.F", "deaths.M",
	"egg.total", "egg.layPct", "egg.guide", "egg.inc", "egg.incPct", "egg.jos", "egg.josPct",
	"feed.kg.F", "feed.kg.M", "sold.F", "sold.M",
	"feed.g.F", "feed.g.guide.F", "feed.g.M", "feed.g.guide.M",
	"weight.F", "weight.guide.F", "weight.diffPct.F", "weight.M", "weight.guide.M", "weight.diffPct.M",
	"weight.cv.F", "weight.cv.M", "weight.unif.F", "weight.unif.M",
	"feed.g.diffPct.F", "feed.g.diffPct.M", "feed.state",
	"mortality.F", "mortality.M", "cumPct.F", "cumPct.M", "cull.F", "cull.M",
	"sexing.F", "sexing.M", "transfer.F", "transfer.M", "placed.F", "placed.M",
	"hens", "egg.diffPts", "egg.state", "egg.cat1Pct", "egg.cat2Pct", "egg.cat3Pct", "egg.weightG",
	"delivery.lei",
	periodtable.KeyDeliveryKgPrefix + "0b9f2a64-0000-4000-8000-000000000001",
	periodtable.KeyStockKgPrefix + "0b9f2a64-0000-4000-8000-000000000001",
	"egg.total@H7", // a detail group's id carries its scope
}

func TestFormatOfCoversEveryBuilderLeaf(t *testing.T) {
	for _, id := range builderLeafIDs {
		if _, ok := formatOf(periodtable.Leaf{ID: id}); !ok {
			t.Errorf("no format for leaf %q", id)
		}
	}
	for id, want := range map[string]string{
		"egg.total": FormatCount, "feed.kg.F@H7": FormatKg, "delivery.lei": FormatLei,
		"egg.layPct": FormatDec1, "stock.kg.abc": FormatKg, "egg.state": FormatText,
	} {
		if got, _ := formatOf(periodtable.Leaf{ID: id}); got != want {
			t.Errorf("formatOf(%q) = %q, want %q", id, got, want)
		}
	}
	if _, ok := formatOf(periodtable.Leaf{ID: "price.new"}); ok {
		t.Error("an unknown leaf reported a format")
	}
}

func TestFileName(t *testing.T) {
	for _, c := range []struct {
		farm, tab string
		from, to  int
		want      string
	}{
		{"Hîrbovăț", "pasari", 20, 59, "Hirbovat-Pasari-SAPT20-59.xlsx"},
		{"Telița creștere", "Hrană", 1, 5, "Telita-crestere-Hrana-SAPT1-5.xlsx"},
		{" ../x\"y ", "ș", 2, 3, "X-y-S-SAPT2-3.xlsx"},
	} {
		if got := FileName(c.farm, c.tab, c.from, c.to); got != c.want {
			t.Errorf("FileName(%q, %q) = %q, want %q", c.farm, c.tab, got, c.want)
		}
	}
}
