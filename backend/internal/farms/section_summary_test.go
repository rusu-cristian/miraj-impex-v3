package farms

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// jsonOf is v as JSON.
func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) sectionSummaryJSON(t *testing.T, in SectionInput) string {
	t.Helper()
	res, err := BuildSectionSummary(t.Context(), f.d.App, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestBuildSectionSummary (criterion 2, plan M6-D10): the farm summary's
// pipeline on a section's scope. On summaryData at the end of 18.11: H5.1
// ♀ 48 · ♂ 10, H5.2 ♀ 35; H5 entered ♀ 100 · ♂ 10 from Telița, its deaths
// are ♀ 2 (10.11) + 1 + cull 1 (18.11), it sold ♀ 5 (12.11); H5 laid 38 and
// 40 eggs on 17 and 18.11 with 85 hens at the start of each day.
func TestBuildSectionSummary(t *testing.T) {
	f := newFixture(t)
	f.summaryData()
	viewer := principal(auth.Viewer, f.hirbovat)

	got := f.sectionSummaryJSON(t, f.sectionInput(viewer, "H5", nil))
	expectJSON(t, got,
		// SAPT 59: 78 eggs ÷ 170 hen-days.
		`"readout":{"kind":"lay","label":"SAPT 59 · efectiv 45,9% · ghid 57,6% · −11,7 pct","value":45.8824,"guide":57.6,"status":"abatere","series":[{"sapt":20,`,
		`{"sapt":59,"value":45.8824,"guide":57.6}]}`,
		`{"id":"alive","F":83,"M":10,"arrivals":{"F":100,"M":10},"sold":{"F":5,"M":0}}`,
		`{"id":"cumMortality","F":4,"M":0,"guideF":7.25,"status":"in_norma","note":"(ghid din intrarea în ouat)","deaths":{"F":4,"M":0}}`,
		`{"id":"weight","F":3960,"M":4870,"guide":null,"reason":"no_guide","at":"2026-11-10","section":"H5.1"}`,
		// ♀ 1000 × (8 + 5,6) kg ÷ 85 birds = 160 g; ♂ 1,44 kg ÷ 10 = 144 g.
		`{"id":"feedToday","F":160,"M":144,"guideF":157,"guideM":156,"status":"in_norma"}`,
		// 40 eggs ÷ 85 hens; one egg unit.
		`{"id":"layToday","value":47.0588,"guide":57.6,"diffPts":-10.5412,"status":"abatere","eggs":40,"halls":1}]`,
		`"tiles":[],"alerts":[],"latest":[{"entryId":`,
	)
	if strings.Contains(got, `"feedDaysLeft"`) || strings.Contains(got, `"hall":"`) {
		t.Errorf("a hall's summary has no feed days left and names no hall: %s", got)
	}

	// A compartment: its own birds, base and deaths; its hall's eggs, named.
	got = f.sectionSummaryJSON(t, f.sectionInput(viewer, "H5.1", nil))
	expectJSON(t, got,
		`"value":45.8824,"guide":57.6,"status":"abatere","hall":"H5","series":[`,
		`{"id":"alive","F":48,"M":10,"arrivals":{"F":60,"M":10},"sold":{"F":0,"M":0}}`,
		`{"id":"cumMortality","F":6.6667,"M":0,`,
		`{"id":"feedToday","F":160,"M":144,`,
		`{"id":"layToday","value":47.0588,"guide":57.6,"diffPts":-10.5412,"status":"abatere","eggs":40,"halls":1,"hall":"H5"}]`,
	)

	// An emptied section: ♀ 3 moved in from H5.1 (outside H7, so in its base), sold 14.11.
	got = f.sectionSummaryJSON(t, f.sectionInput(viewer, "H7", nil))
	expectJSON(t, got,
		`"readout":null`,
		`{"id":"alive","F":0,"M":0,"arrivals":{"F":3,"M":0},"sold":{"F":3,"M":0}}`,
		`"weight","F":null,"M":null,"guide":null,"reason":"no_weighing","at":null,"section":null}`,
		`"note":"H7 goală din 14.11"}`,
		`{"id":"layToday","value":null,"guide":57.6,"diffPts":null,"eggs":0,"halls":0}]`,
		`"tiles":[]`,
	)

	// A growth section: Telița T1, its weighing day as the readout series.
	d := day(2026, time.February, 24)
	f.exec(`insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g) values ($1, $2, $3, $4, 'F', 2553)`,
		f.entry("weighing", f.telita, nil, d), f.telita, f.sec["T1"], d)
	f.exec(`insert into guide_week (guide_id, week, sex, body_weight_g) values ($1, 20, 'F', 2370)`, f.guideGrow)
	expectJSON(t, f.sectionSummaryJSON(t, f.sectionInput(owner(), "T1", nil)),
		`"readout":{"kind":"weight","label":"SAPT 21 · efectiv 2`+nnbsp+`553 g · ghid 2`+nnbsp+`370 g · +7,7%","value":2553,"guide":2370,"status":"abatere",`+
			`"series":[{"sapt":21,"date":"2026-02-24","value":2553,"guide":2370}]}`,
		`{"id":"alive","F":0,"M":0,"arrivals":{"F":100,"M":20},"sold":{"F":0,"M":0}}`,
	)
}

// TestBuildSectionSummaryLatest (criterion 4): a section's latest records
// are Latest's for the section: the rows touching it (a hall's
// compartments included), never another section's, a delivery or a cycle
// mark (those have no section).
func TestBuildSectionSummaryLatest(t *testing.T) {
	f := newFixture(t)
	f.summaryData()
	ctx := t.Context()
	p := principal(auth.Manager, f.hirbovat)
	res, err := BuildSectionSummary(ctx, f.d.App, f.sectionInput(p, "H5", nil))
	if err != nil {
		t.Fatal(err)
	}
	cycle, err := calc.CycleByID(ctx, f.d.App, f.hirbovat, f.cycleH26)
	if err != nil {
		t.Fatal(err)
	}
	h5 := f.sec["H5"]
	want, err := Latest(ctx, f.d.App, p, f.hirbovat, &h5, cycle.Cycle, today, today)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := jsonOf(t, res.Latest), jsonOf(t, want); got != want {
		t.Errorf("latest = %s,\nLatest = %s", got, want)
	}
	if len(res.Latest) == 0 {
		t.Fatal("no latest rows")
	}
	for _, r := range res.Latest {
		if r.Kind == "delivery" || r.Kind == JournalKindCycle || r.Summary == "Vânzare · H7" {
			t.Errorf("row %q does not touch H5", r.Summary)
		}
	}
}

func TestBuildSectionSummaryEdges(t *testing.T) {
	f := newFixture(t)
	const empty = `{"readout":null,"stats":[],"tiles":[],"alerts":[],"latest":[]}`
	if got := f.sectionSummaryJSON(t, f.sectionInput(owner(), "N1", nil)); got != empty {
		t.Errorf("a farm without a cycle = %s, want %s", got, empty)
	}
	in := f.sectionInput(owner(), "H5", nil)
	in.Period = calc.Period{Kind: calc.PeriodInterval, From: day(2025, time.January, 1), To: day(2025, time.January, 31)}
	if got := f.sectionSummaryJSON(t, in); got != empty {
		t.Errorf("a period outside the cycle = %s, want %s", got, empty)
	}
	// A past cycle without a flock count: no counts, as the farm's.
	expectJSON(t, f.sectionSummaryJSON(t, f.sectionInput(owner(), "H5", &f.cycleH25)),
		`{"id":"alive","F":null,"M":null,"arrivals":{"F":null,"M":null},"sold":{"F":null,"M":null}}`)

	for _, tc := range []struct {
		name string
		in   SectionInput
		want error
	}{
		{"unknown section", SectionInput{Principal: owner(), SectionID: uuid.New(), Today: today, Now: testdb.Now()}, ErrSectionNotFound},
		{"another farm's cycle", f.sectionInput(owner(), "H5", &f.cycT), ErrCycleNotFound},
		{"interval in the future", func() SectionInput {
			in := f.sectionInput(owner(), "H5", nil)
			in.Period = calc.Period{Kind: calc.PeriodInterval, From: day(2026, time.November, 1), To: day(2026, time.November, 20)}
			return in
		}(), calc.ErrIntervalFuture},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := BuildSectionSummary(t.Context(), f.d.App, tc.in)
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if res.Stats == nil || res.Latest == nil {
				t.Errorf("nil lists on error: %+v", res)
			}
		})
	}
}
