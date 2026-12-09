package farms_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// TestSummaryAlertsSeeded: the S4 "De verificat" rows of Hîrbovăț per role on
// 18.11.2026 (M8 T5, Q5, Q6), and [] for a past cycle and an empty farm.
func TestSummaryAlertsSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	hirbovat, telita := seededFarm(t, d.App, "hirbovat"), seededFarm(t, d.App, "telita")
	principals := map[string]auth.Principal{
		"owner":   {Role: auth.Owner},
		"manager": {Role: auth.Manager, FarmIDs: []uuid.UUID{hirbovat, telita}},
		"viewer":  {Role: auth.Viewer, FarmIDs: []uuid.UUID{hirbovat}},
	}
	summary := func(role string, farm uuid.UUID, cycle *uuid.UUID) []alerts.Item {
		t.Helper()
		res, err := farms.BuildSummary(ctx, d.App, farms.Input{
			Principal: principals[role], FarmID: farm, CycleID: cycle, Today: testdb.Today, Now: testdb.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Alerts == nil {
			t.Fatalf("%s alerts are nil, want []", role)
		}
		return res.Alerts
	}
	type row struct{ Kind, Title, Sub string }
	rows := func(items []alerts.Item) []row {
		out := make([]row, len(items))
		for i, it := range items {
			out[i] = row{it.Kind, it.Title, it.Sub}
		}
		return out
	}
	lay := []row{
		{"lay", "H5 · ouat 45,3% · ghid 57,6% · −12,3 pct", "18.11.2026 · SAPT 59 · sub ghid din 01.11.2026"},
		{"lay", "H6 · ouat 34,9% · ghid 57,6% · −22,7 pct", "18.11.2026 · SAPT 59 · sub ghid din 01.11.2026"},
	}
	missing := []row{
		{"missing", "H7.1 · hrană ♀ – lipsă", "13.11.2026 · SAPT 58"},
		{"missing", "H7.2 · hrană ♀ – lipsă", "13.11.2026 · SAPT 58"},
	}
	unpriced := row{"unpriced", "Hrană · 4 livrări fără preț · 18\u202f160 kg", "17.02–12.11.2026 · așteaptă prețul"}
	for _, c := range []struct {
		role string
		want []row
	}{
		{"owner", slices.Concat(lay, missing, []row{unpriced})},
		{"manager", lay},
		{"viewer", slices.Concat(lay, missing)},
	} {
		if got := rows(summary(c.role, hirbovat, nil)); !slices.Equal(got, c.want) {
			t.Errorf("%s alerts = %v, want %v", c.role, got, c.want)
		}
	}

	// A past cycle shows no alerts, nor does a farm without an open cycle.
	_, past := seria2025(t, d.App)
	if got := summary("owner", hirbovat, &past.ID); len(got) != 0 {
		t.Errorf("Seria 2025 alerts = %v, want []", got)
	}
	if got := summary("owner", telita, nil); len(got) != 0 {
		t.Errorf("Telița alerts = %v, want []", got)
	}
}

// TestSectionSummaryAlertsSeeded: a hall's summary has its own lay item, and
// a compartment of an empty hall its ♀ missing item (Q6).
func TestSectionSummaryAlertsSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	owner := auth.Principal{Role: auth.Owner}
	alertsOf := func(code string) []alerts.Item {
		t.Helper()
		res, err := farms.BuildSectionSummary(t.Context(), d.App, farms.SectionInput{
			Principal: owner, SectionID: seededSection(t, d.App, "hirbovat", code), Today: testdb.Today, Now: testdb.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return res.Alerts
	}
	if got := alertsOf("H5"); len(got) != 1 || got[0].Kind != "lay" || got[0].Section != "H5" {
		t.Errorf("H5 alerts = %+v, want its lay item", got)
	}
	got := alertsOf("H7.1")
	if len(got) != 1 || got[0].Title != "H7.1 · hrană ♀ – lipsă" {
		t.Errorf("H7.1 alerts = %+v, want its ♀ missing item", got)
	}
}

// TestBuildFarmCardSeeded: the two Acasă cards on 18.11.2026 (goldens 10, 12, 13).
func TestBuildFarmCardSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	card := func(key string) farms.FarmCard {
		t.Helper()
		c, err := farms.BuildFarmCard(ctx, d.App, farms.Input{
			Principal: auth.Principal{Role: auth.Owner}, FarmID: seededFarm(t, d.App, key), Today: testdb.Today, Now: testdb.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	h := card("hirbovat")
	if h.State != farms.CardOpen || h.Empty != nil || h.Cycle == nil || !h.Cycle.Open || h.Cycle.Series != "Seria 2026" ||
		h.Cycle.SaptSpan[1] != 59 || h.Guide == nil || h.Guide.Name != "Ross 308 ouat" {
		t.Errorf("Hîrbovăț card = %+v", h)
	}
	var ids []string
	for _, st := range h.Stats {
		switch st := st.(type) {
		case farms.AliveStat:
			ids = append(ids, st.ID)
			if *st.F != 12561 || *st.M != 794 {
				t.Errorf("alive = %d · %d, want 12561 · 794", *st.F, *st.M)
			}
		case farms.LayTodayStat:
			ids = append(ids, st.ID)
			if v := st.Value.Decimal().StringFixed(1); v != "41.1" || st.Guide.Decimal().StringFixed(1) != "57.6" || st.Status == nil || *st.Status != "abatere" {
				t.Errorf("layToday = %v vs %v %v, want 41,1 vs 57,6 abatere", v, st.Guide, st.Status)
			}
		case farms.CumMortalityStat:
			ids = append(ids, st.ID)
			if st.F.Decimal().StringFixed(2) != "5.66" || st.M.Decimal().StringFixed(2) != "34.66" ||
				st.GuideF.Decimal().StringFixed(2) != "7.25" || st.Status == nil || *st.Status != "in_norma" {
				t.Errorf("cumMortality = %v · %v guide %v %v", st.F, st.M, st.GuideF, st.Status)
			}
		default:
			t.Errorf("unexpected stat %T", st)
		}
	}
	if want := []string{"alive", "layToday", "cumMortality"}; !slices.Equal(ids, want) {
		t.Errorf("stat ids = %v, want %v", ids, want)
	}

	tl := card("telita")
	if tl.State != farms.CardEmpty || len(tl.Stats) != 0 || tl.Cycle == nil || tl.Cycle.Open || tl.Cycle.Series != "Seria 2026" ||
		tl.Guide == nil || tl.Guide.Name != "Ross 308 creștere" || tl.Empty == nil || tl.Empty.Since == nil || tl.Empty.Since.String() != "2026-02-28" ||
		tl.Empty.Label != "Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21." {
		t.Errorf("Telița card = %+v empty %+v", tl, tl.Empty)
	}
}
