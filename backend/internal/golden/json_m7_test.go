package golden_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// The M7 JSON golden files of D13 (plan M7-D13), under testdata/entries/: the
// Vânzare and Transfer forms as the owner and the manager see them, the
// Vânzare replay (the owner deletes the seeded 18.11 sale), the dry runs
// and the 409 of a sale that empties the farm, the 18.11 sale as an entry
// read and the manual cycle dry run, on the dev seed as of 18.11.2026 12:00.
// Reads and dry runs use the seed; the replay files use their own seeded
// database. They are a test of their own so that -update rewrites only them:
//
//	go test ./internal/golden -run 'TestJSONGoldenM7$' -update

// m7NullableKeys are the keys the M7 responses write as null on purpose: a
// pointer field (no cycle, no guide, no empty farm, no buyer or note, an
// entry that is not corrected, no lock) and a reason or cursor that is not
// set. Any other null is a list the encoder should have written as [] (§7.0a).
var m7NullableKeys = []string{"alive", "buyer", "corrected", "cycle", "empty", "guide", "lockedReason", "more", "nextCursor", "note", "reason", "since", "start"}

// m7NullLists returns the path of every null in v that is not a nullable key
// (a null array element, or a null under a key that is not allowed to be null).
func m7NullLists(v any) []string { return nullLists(v, m7NullableKeys) }

// nullLists is m7NullLists with the keys allowed to be null given.
func nullLists(v any, nullable []string) []string {
	var out []string
	var walk func(v any, path string)
	walk = func(v any, path string) {
		switch v := v.(type) {
		case map[string]any:
			for k, e := range v {
				p := joinPath(path, k)
				if e == nil && !slices.Contains(nullable, k) {
					out = append(out, p)
				}
				walk(e, p)
			}
		case []any:
			for i, e := range v {
				p := fmt.Sprintf("%s[%d]", path, i)
				if e == nil {
					out = append(out, p)
				}
				walk(e, p)
			}
		}
	}
	walk(v, "")
	slices.Sort(out)
	return out
}

// checkM7File fails the test when the golden body has a null list or a
// price key (plan M7-D13: no null array and no price key in the new files).
func checkM7File(t *testing.T, body []byte) {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	if p := m7NullLists(v); len(p) > 0 {
		t.Errorf("null lists at %q", p)
	}
	found, err := priceFields(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) > 0 {
		t.Errorf("price keys at %q", found)
	}
}

// m7Golden checks body and compares it with testdata/entries/name.
func m7Golden(t *testing.T, tokens map[uuid.UUID]string, name string, body []byte, write bool) {
	t.Helper()
	got := normalise(t, json.RawMessage(body), tokens)
	if write {
		got = normaliseWrites(t, got)
	}
	checkM7File(t, got)
	compareGolden(t, filepath.Join("entries", name), got)
}

// m7OK is the body of c, which must have status want.
func m7OK(t *testing.T, c m7Call, want int) []byte {
	t.Helper()
	if c.status != want {
		t.Fatalf("status %d %s, want %d", c.status, c.body, want)
	}
	return c.body
}

// m7SaleOfEighteenth is the id of the seeded 18.11.2026 sale of Hîrbovăț.
func m7SaleOfEighteenth(t *testing.T, b *board) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := b.d.App.QueryRow(t.Context(),
		`select id from entry where kind = 'sale' and date = '2026-11-18' and farm_id = $1`, b.hirbovat).Scan(&id); err != nil {
		t.Fatalf("the 18.11 sale: %v", err)
	}
	return id
}

func TestJSONGoldenM7(t *testing.T) {
	seed := newBoard(t)
	manager := seededPrincipal(t, seed.d.App, "ion.rusu")
	allBirds := [][3]any{{"H5.1", 4263, 342}, {"H5.2", 4281, 323}, {"H6.1", 3542, 124}, {"H6.2", 475, 5}}
	transfer := `{"date":"2026-11-18","fromSectionId":"` + seed.sectionOf(t, "hirbovat", "H6.2").String() +
		`","toSectionId":"` + seed.sectionOf(t, "telita", "H1").String() + `","F":475,"M":5,"dryRun":true}`
	cycle := `{"date":"2026-11-18","guideId":null,"reason":"Început de ciclu nou.","dryRun":true}`
	saleForm := "/api/forms/sale?farmId=" + seed.hirbovat.String() + "&date=2026-11-18"
	seedCases := []struct {
		file  string
		call  m7Call
		want  int
		write bool
	}{
		{"form_sale_hirbovat.json", seed.do(t, seed.owner, http.MethodGet, saleForm, ""), http.StatusOK, false},
		{"form_transfer_owner.json", seed.do(t, seed.owner, http.MethodGet, "/api/forms/transfer?date=2026-11-18", ""), http.StatusOK, false},
		{"form_transfer_manager.json", seed.do(t, manager, http.MethodGet, "/api/forms/transfer?date=2026-11-18", ""), http.StatusOK, false},
		{"sale_confirm_required.json", seed.do(t, seed.owner, http.MethodPost, "/api/entries/sale", seed.saleBody(t, allBirds, "")), http.StatusConflict, true},
		{"entry_read_sale_1811.json", seed.do(t, seed.owner, http.MethodGet, "/api/entries/"+m7SaleOfEighteenth(t, seed).String(), ""), http.StatusOK, false},
		{"transfer_dryrun_ciclu_nou.json", seed.do(t, seed.owner, http.MethodPost, "/api/entries/transfer", transfer), http.StatusOK, true},
		{"cycle_new_dryrun_hirbovat.json", seed.do(t, seed.owner, http.MethodPost, "/api/farms/"+seed.hirbovat.String()+"/cycles", cycle), http.StatusOK, true},
	}
	seedTokens := idTokens(t, t.Context(), seed.d.App)
	for _, tc := range seedCases {
		t.Run(tc.file, func(t *testing.T) { m7Golden(t, seedTokens, tc.file, m7OK(t, tc.call, tc.want), tc.write) })
	}

	// The replay: the owner deletes the 18.11 sale on a database of its own,
	// then the form and the partial sale's dry run are read.
	replay := newBoard(t)
	replay.deleteSaleOfEighteenth(t)
	replayForm := "/api/forms/sale?farmId=" + replay.hirbovat.String() + "&date=2026-11-18"
	partial := replay.saleBody(t, [][3]any{{"H6.1", 676, 201}, {"H6.2", 1155, 88}}, `,"dryRun":true`)
	replayCases := []struct {
		file  string
		call  m7Call
		want  int
		write bool
	}{
		{"form_sale_hirbovat_replay.json", replay.do(t, replay.owner, http.MethodGet, replayForm, ""), http.StatusOK, false},
		{"sale_dryrun_partial_replay.json", replay.do(t, replay.owner, http.MethodPost, "/api/entries/sale", partial), http.StatusOK, true},
	}
	replayTokens := idTokens(t, t.Context(), replay.d.App)
	for _, tc := range replayCases {
		t.Run(tc.file, func(t *testing.T) { m7Golden(t, replayTokens, tc.file, m7OK(t, tc.call, tc.want), tc.write) })
	}
}
