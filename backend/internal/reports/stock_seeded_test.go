package reports_test

import (
	"encoding/json"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
)

func TestBuildStockEqualsFeedStock(t *testing.T) {
	s := newSeeded(t)
	got, err := reports.BuildStock(t.Context(), s.d.App, s.input(s.manager))
	if err != nil {
		t.Fatal(err)
	}
	feed, err := reports.BuildFeed(t.Context(), s.d.App, s.input(s.manager))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no stock rows")
	}
	want, _ := json.Marshal(feed.Stock)
	have, _ := json.Marshal(got)
	if string(want) != string(have) {
		t.Errorf("BuildStock != BuildFeed.Stock:\nfeed  %s\nstock %s", want, have)
	}
}
