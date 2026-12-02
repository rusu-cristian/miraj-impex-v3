package golden_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/golden"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
)

// The M6 JSON golden files of /api/table and /api/charts (plan M6-D11):
// the Păsări, Hrană, Greutate and Producție tabs with detail, the section
// and series views, and the charts, on the dev seed as of 18.11.2026 12:00,
// built as the service builds them for the caller (m6Input). They are a
// test of their own so that -update rewrites only them:
//
//	go test ./internal/golden -run 'TestJSONGoldenM6Tables$' -update

// m6Input is the Input the PeriodTable service gives p
// (periodtable.Service.read): every farm for the owner, else p's farms;
// prices for the owner and the manager only (plan M6-D5).
func m6Input(p auth.Principal, q periodtable.TableQuery) periodtable.Input {
	return periodtable.Input{
		Query: q, Today: golden.AsOf, Now: golden.Now,
		Farms:  calc.FarmFilter{All: p.Role == auth.Owner, IDs: p.FarmIDs},
		Prices: p.Role == auth.Owner || p.Role == auth.Manager,
	}
}

// sectionID is the id of section code of the farm with name key farmKey.
func sectionID(t *testing.T, q dbq.DBTX, farmKey, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := q.QueryRow(t.Context(), `select s.id from section s join farm f on f.id = s.farm_id
		where f.name_key = $1 and s.code = $2`, farmKey, code).Scan(&id); err != nil {
		t.Fatalf("section %s/%s: %v", farmKey, code, err)
	}
	return id
}

// m6Normalise is normalise with every object's keys sorted. The Hrană cells
// hold a map keyed by feed type (delivery.kg.<feed type>, stock.kg.<feed
// type>): the encoder sorts those keys by the feed types' random ids, and
// normalise replaces the ids only afterwards, so the tokenised keys would
// come out in another order on each import. A JSON object's key order
// carries no meaning, so the M6 files sort the keys after tokenising.
func m6Normalise(t *testing.T, v any, tokens map[uuid.UUID]string) []byte {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(normalise(t, v, tokens)))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestJSONGoldenM6Tables(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	viewer := f.viewer()
	h := "view=farm&farmId=" + f.hirbovat.String()
	tl := "view=farm&farmId=" + f.telita.String()
	sec := func(code string) string {
		return "view=section&sectionId=" + sectionID(t, f.db, "hirbovat", code).String()
	}
	s26 := "view=series&seriesId=" + f.seria2026.String()
	s25 := "view=series&seriesId=" + f.seria2025.String()
	cases := []struct {
		file   string
		p      auth.Principal
		query  string
		charts bool // /api/charts (BuildCharts) instead of /api/table (Build)
	}{
		{"table_farm_pasari_cycle.json", owner, h + "&tab=pasari", false},
		{"table_farm_pasari_halls.json", owner, h + "&tab=pasari&detail=halls", false},
		{"table_farm_pasari_sections_grain_week.json", owner, h + "&tab=pasari&detail=sections&grain=week", false},
		{"table_farm_hrana_cycle_owner.json", owner, h + "&tab=hrana", false},
		{"table_farm_hrana_cycle_viewer.json", viewer, h + "&tab=hrana", false},
		{"table_farm_greutate_cycle.json", owner, h + "&tab=greutate", false},
		{"table_farm_greutate_telita.json", owner, tl + "&tab=greutate", false},
		{"table_farm_productie_cycle.json", owner, h + "&tab=productie", false},
		{"table_farm_productie_sections.json", owner, h + "&tab=productie&detail=sections", false},
		{"table_section_h5_pasari_weeks8.json", owner, sec("H5") + "&tab=pasari&period=weeks:8&count=8", false},
		{"table_section_h51_productie.json", owner, sec("H5.1") + "&tab=productie", false},
		{"table_section_h7_pasari.json", owner, sec("H7") + "&tab=pasari", false},
		{"table_series_seria2026_pasari.json", owner, s26 + "&tab=pasari", false},
		{"table_series_seria2026_pasari_fromsapt1.json", owner, s26 + "&tab=pasari&fromSapt=1", false},
		{"table_series_seria2025_pasari.json", owner, s25 + "&tab=pasari", false},
		{"charts_farm_pasari.json", owner, h + "&tab=pasari", true},
		{"charts_farm_hrana_owner.json", owner, h + "&tab=hrana", true},
		{"charts_farm_hrana_viewer.json", viewer, h + "&tab=hrana", true},
		{"charts_farm_greutate_telita.json", owner, tl + "&tab=greutate", true},
		{"charts_farm_productie.json", owner, h + "&tab=productie", true},
		{"charts_series_pasari.json", owner, s26 + "&tab=pasari", true},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			in := m6Input(tc.p, tableQuery(t, tc.query))
			var res any
			var err error
			if tc.charts {
				res, err = periodtable.BuildCharts(ctx, f.db, in)
			} else {
				res, err = periodtable.Build(ctx, f.db, in)
			}
			if err != nil {
				t.Fatalf("%s: %v", tc.query, err)
			}
			if p := nullContainers(res); len(p) > 0 {
				t.Errorf("null lists at %q", p)
			}
			got := m6Normalise(t, res, f.tokens)
			if tc.p.Role == auth.Viewer {
				found, err := priceFields(got)
				if err != nil {
					t.Fatal(err)
				}
				if len(found) > 0 {
					t.Errorf("a viewer response carries prices %q", found)
				}
			}
			compareGolden(t, filepath.Join("periodtable", tc.file), got)
		})
	}
}
