package entries_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

func (e weighingEnv) form(p auth.Principal, farm uuid.UUID, params map[string]string) (int, entries.WeighingFormResponse, string) {
	e.t.Helper()
	q := url.Values{"farmId": {farm.String()}}
	for k, v := range params {
		q.Set(k, v)
	}
	w := e.do(p, http.MethodGet, "/api/forms/weighing?"+q.Encode(), nil)
	var res entries.WeighingFormResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			e.t.Fatal(err)
		}
	}
	return w.Code, res, w.Body.String()
}

// T6 criterion 2 on the dev seed: Telița H1 ♀ on 24.02.2026 (the imported
// 2 553 g row, guide 2 370 g at the end of SAPT 20, the week before's 2 429 g).
func TestWeighingFormTelitaSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	owner := seededUser(t, e.d.App, "ion.rusu")
	telita := seededFarm(t, e.d.App, "telita")
	h1 := e.section(telita, "H1")
	code, res, body := e.form(owner, telita, map[string]string{"date": "2026-02-24", "sectionId": h1.String()})
	if code != http.StatusOK {
		t.Fatalf("GET = %d %s", code, body)
	}
	if res.SAPT == nil || *res.SAPT != 21 || res.LockedReason != nil {
		t.Errorf("sapt/lock = %v %v", res.SAPT, res.LockedReason)
	}
	s := res.Selected
	if s == nil {
		t.Fatalf("no selection: %s", body)
	}
	if s.Sex != "F" || !s.SexFixed || s.SexHint == nil || *s.SexHint != "H1 are doar găini." {
		t.Errorf("sex = %s fixed %v hint %v", s.Sex, s.SexFixed, s.SexHint)
	}
	if s.Guide == nil || s.Guide.Week != 20 || s.Guide.G.String() != "2370" ||
		s.GuideLine == nil || *s.GuideLine != "ghid la sfârșitul SAPT 20: 2 370 g" {
		t.Errorf("guide = %+v line %v", s.Guide, s.GuideLine)
	}
	if p := s.Previous; p == nil || p.Date != timex.MustDay(2026, time.February, 17) || p.AvgWeightG.String() != "2429" || p.Label != "Săpt. trecută" {
		t.Errorf("previous = %+v", s.Previous)
	}
	x := s.Existing
	if x == nil || x.Author != nil || x.At != nil || x.Note != "Importat din registru." || x.Values.AvgWeightG.String() != "2553" ||
		x.Actions.Correct {
		t.Errorf("existing = %+v", x)
	}
}

// The vet's form on Hîrbovăț today (no guide row, nothing on the key) and on a
// past day; a future day, an unknown parameter and a viewer are refused.
func TestWeighingFormHirbovatSeeded(t *testing.T) {
	e := newWeighingEnv(t)
	hirb := seededFarm(t, e.d.App, "hirbovat")
	vet := seededUser(t, e.d.App, "dr.ceban")
	h51 := e.section(hirb, "H5.1")

	code, res, body := e.form(vet, hirb, map[string]string{"sectionId": h51.String(), "sex": "F"})
	if code != http.StatusOK {
		t.Fatalf("GET = %d %s", code, body)
	}
	s := res.Selected
	if res.LockedReason != nil || s == nil || s.Existing != nil || s.Guide != nil ||
		s.GuideLine == nil || *s.GuideLine != "ghid la sfârșitul SAPT 58: – fără date în ghid" {
		t.Errorf("today: lock %v selected %+v", res.LockedReason, s)
	}
	if res.Date != testdb.Today || len(res.Sections) == 0 {
		t.Errorf("date %s sections %d", res.Date, len(res.Sections))
	}

	_, past, _ := e.form(vet, hirb, map[string]string{"date": "2026-11-17"})
	if past.LockedReason == nil || *past.LockedReason != "Pentru zilele trecute cere managerului." {
		t.Errorf("past lock = %v", past.LockedReason)
	}
	if code, _, body := e.form(vet, hirb, map[string]string{"date": "2026-11-19"}); code != http.StatusBadRequest {
		t.Errorf("future = %d %s, want 400", code, body)
	}
	if code, _, _ := e.form(vet, hirb, map[string]string{"bogus": "1"}); code != http.StatusBadRequest {
		t.Errorf("unknown param = %d, want 400", code)
	}
	viewer := auth.Principal{UserID: uuid.New(), Role: auth.Viewer, FarmIDs: []uuid.UUID{hirb}}
	if code, _, _ := e.form(viewer, hirb, nil); code != http.StatusForbidden {
		t.Errorf("viewer = %d, want 403", code)
	}
}
