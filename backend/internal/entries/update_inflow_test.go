package entries

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// newLoweredFixture is a hand-built farm: H9 has 5 ♀ at the start of 17.11
// (a placement of 1.11), a Zilnic save of 17.11 puts a sexing error of +2 on
// them, and a sale of 7 ♀ on saleDay takes the pair to −2 at its end.
func newLoweredFixture(t *testing.T, saleDay timex.Day) (*dailyFixture, uuid.UUID) {
	t.Helper()
	f := newDailyFixture(t)
	f.sec["H9"] = f.id(`insert into section (farm_id, code) values ($1, 'H9') returning id`, f.farmA)
	f.bird(f.misc, "H9", nov1, "F", "placement", 5)
	e := f.delDaily(f.vet, nov17, at0815nov17, 0, delRow{"H9", "F", "sexing_error", 2})
	sale := f.entry(dbq.EntryKindSale, f.farmA, saleDay, f.ion, at0815)
	f.bird(sale, "H9", saleDay, "F", "sale", -7)
	return f, e
}

// lowered is the stored values of Zilnic entry e with section code's ♀ sexing
// error set to n.
func (f *dailyFixture) lowered(e uuid.UUID, code string, n int64) DailyValues {
	v, _ := f.storedValues(e)
	for i, s := range v.Sections {
		if s.SectionID == f.sec[code] && s.F != nil {
			x := *s.F
			x.SexingError = dnum(n)
			v.Sections[i].F = &x
		}
	}
	return v
}

// T10 criterion 5 (Q9, M7-D8): a correction that lowers a positive sexing error
// so that the sale of a later day took the pair's birds out of the section gets
// the sale form: the field names the sale (the count it took) and the least
// count, the banner names the farm. The refused correction writes nothing.
func TestUpdateDailyLoweredInflowSale(t *testing.T) {
	f, e := newLoweredFixture(t, nov18)

	_, err := f.put(f.maria, e, f.lowered(e, "H9", 0), "Numărare greșită.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, httpx.CodeRefused)
	if body.Message != "Corecția ar lăsa Hîrbovăț H9 cu −2 găini de pe 18.11.2026 până azi: vânzarea din 18.11.2026 a golit secțiunea. Nicio secțiune nu poate scădea sub 0." {
		t.Errorf("banner = %q", body.Message)
	}
	if len(body.Refusals) != 1 {
		t.Fatalf("refusals = %+v", body.Refusals)
	}
	r := body.Refusals[0]
	if !strings.HasPrefix(r.Field, "values.sections[") || !strings.HasSuffix(r.Field, ".F.sexingError") ||
		r.Message != "H9 ♀ 0: vânzarea din 18.11.2026 a scos 7 găini din H9. Scrie cel puțin 2." || r.Min == nil || *r.Min != 2 {
		t.Errorf("refusal = %+v", r)
	}
	if rows := f.birdRows(e, "H9", dbq.SexF); len(rows) != 1 || rows[0].Qty != 2 {
		t.Errorf("a refused correction wrote rows: %+v", rows)
	}
}

// The edge of the sale form (Q9): a sale on the entry's own day is not after
// the entry date, so the field and the banner are the Corectează inflow form.
func TestUpdateDailyLoweredInflowSameDaySale(t *testing.T) {
	f, e := newLoweredFixture(t, nov17)

	_, err := f.put(f.maria, e, f.lowered(e, "H9", 0), "Numărare greșită.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, httpx.CodeRefused)
	if body.Message != "Corecția ar lăsa H9 cu −2 găini pe 17.11.2026 și cu −2 găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." {
		t.Errorf("banner = %q", body.Message)
	}
	if len(body.Refusals) != 1 || body.Refusals[0].Message != "H9 ♀ 0: ar lăsa −2 găini azi, 18.11.2026. Scrie cel puțin 2." {
		t.Errorf("refusals = %+v", body.Refusals)
	}
}
