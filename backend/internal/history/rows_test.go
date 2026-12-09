package history

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// toRow keeps the stored pair as {key, old, new}, a cleared value as null,
// and builds the SAPT and the link from the row's first farm.
func TestToRow(t *testing.T) {
	day := timex.MustDay(2026, 11, 17)
	placement, age := timex.MustDay(2025, 10, 12), int16(0) // 17.11.2026 is age 401: SAPT 58
	stored := dbq.HistoryRowsRow{
		ID: 7, At: time.Date(2026, 11, 18, 8, 12, 0, 0, time.UTC), Action: dbq.AuditActionUpdate, SameDayAuthor: true,
		RecordDate: &day, PlacementDate: &placement, AgeAtPlacementDays: &age,
		FarmNames: []string{"Hîrbovăț", "Telița"},
		Changes:   []byte(`[{"key":"H5.2 · găini moarte","section":"H5.2","sex":"F","field":"mortality","old":1,"new":null}]`),
	}
	row, err := toRow(stored)
	if err != nil {
		t.Fatal(err)
	}
	if row.Farm != "Hîrbovăț · Telița" || row.ActionLabel != "modificat" || row.User != nil || row.Sapt == nil || *row.Sapt != 58 ||
		row.Link == nil || *row.Link != "/ferme/hirbovat?zi=2026-11-17" {
		t.Errorf("row = %+v", row)
	}
	if len(row.Changes) != 1 || row.Changes[0].Key != "H5.2 · găini moarte" || !row.Changes[0].Old.Equal(audit.Int(1)) || !row.Changes[0].New.IsNull() {
		t.Errorf("changes = %+v", row.Changes)
	}

	// Without a farm, a date or a cycle: no link, no SAPT, and `changes` is [] not null.
	bare, err := toRow(dbq.HistoryRowsRow{Action: dbq.AuditActionDelete, Changes: []byte(`[]`)})
	if err != nil {
		t.Fatal(err)
	}
	if bare.Link != nil || bare.Sapt != nil || bare.Changes == nil || bare.ActionLabel != "șters" {
		t.Errorf("bare row = %+v", bare)
	}
	if _, err := toRow(dbq.HistoryRowsRow{Changes: []byte(`{"not":"a list"}`)}); err == nil {
		t.Error("a malformed changes column is an error")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := Cursor{At: time.Date(2026, 11, 18, 10, 12, 0, 123456000, time.FixedZone("EET", 2*3600)), ID: 42}
	got, err := ParseCursor(c.String())
	if err != nil || !got.At.Equal(c.At) || got.ID != 42 {
		t.Errorf("round trip = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "!!", "MTIzfDQ", Cursor{At: c.At}.String()} {
		if _, err := ParseCursor(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestChipsInFixedOrder(t *testing.T) {
	got := chipTypes(chipsOf([]string{"oua", "unknown", "mortalitate", "pret", "ciclu"}))
	if want := []string{"mortalitate", "pret", "oua", "ciclu"}; !slices.Equal(got, want) {
		t.Errorf("chips = %q, want %q", got, want)
	}
}

func chipTypes(cs []Chip) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Type)
	}
	return out
}

func TestParseQueryDefaults(t *testing.T) {
	q, err := parseQuery(url.Values{})
	if err != nil || q.Period.Weeks != 4 || q.Period.Kind != "weeks" || q.Limit != 0 || q.Types != nil || q.EntryID != nil {
		t.Errorf("defaults = %+v, %v", q, err)
	}
	q, err = parseQuery(url.Values{"period": {"all"}, "types": {"pret,oua"}, "limit": {"100"}})
	if err != nil || q.Period.Kind != "all" || !slices.Equal(q.Types, []string{"pret", "oua"}) || q.Limit != 100 {
		t.Errorf("query = %+v, %v", q, err)
	}
}
