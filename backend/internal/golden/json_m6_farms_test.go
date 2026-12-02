package golden_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/golden"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// The M6 JSON golden files of the farms package (plan M6-D11): the section
// pages of H5, H5.1 and H7, H5's section summary, Telița's summary (growth
// readout series) and Hîrbovăț's Jurnal page 1 for the owner and, with
// types, for a viewer, on the dev seed as of 18.11.2026 12:00. A test of
// its own so that -update rewrites only them:
//
//	go test ./internal/golden -run 'TestJSONGoldenM6Farms$' -update

// journalPage is farms.BuildJournal with its nextCursor written as
// <journalCursor:date/instant/id>: the cursor is base64 of the row's id,
// which is random per import; normalise then turns the id into its token.
func journalPage(ctx context.Context, q dbq.DBTX, in farms.JournalInput) (farms.JournalResponse, error) {
	res, err := farms.BuildJournal(ctx, q, in)
	if err != nil || res.NextCursor == nil {
		return res, err
	}
	c, err := farms.ParseJournalCursor(*res.NextCursor)
	if err != nil {
		return res, err
	}
	s := fmt.Sprintf("<journalCursor:%s/%s/%s>", c.Date, c.K.UTC().Format(time.RFC3339Nano), c.ID)
	res.NextCursor = &s
	return res, nil
}

func TestJSONGoldenM6Farms(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	sec := func(code string) farms.SectionInput {
		return farms.SectionInput{Principal: owner, SectionID: sectionID(t, f.db, "hirbovat", code), Today: golden.AsOf, Now: golden.Now}
	}
	journal := func(p auth.Principal, types []string) farms.JournalInput {
		return farms.JournalInput{Principal: p, FarmID: f.hirbovat, Types: types, Today: golden.AsOf, Now: golden.Now}
	}
	cases := []struct {
		file   string
		build  func() (any, error)
		viewer bool
	}{
		{"section_page_h5.json", func() (any, error) { return farms.BuildSectionPage(ctx, f.db, sec("H5")) }, false},
		{"section_page_h51.json", func() (any, error) { return farms.BuildSectionPage(ctx, f.db, sec("H5.1")) }, false},
		{"section_page_h7.json", func() (any, error) { return farms.BuildSectionPage(ctx, f.db, sec("H7")) }, false},
		{"section_summary_h5.json", func() (any, error) { return farms.BuildSectionSummary(ctx, f.db, sec("H5")) }, false},
		{"summary_telita.json", func() (any, error) { return farms.BuildSummary(ctx, f.db, f.input(owner, f.telita)) }, false},
		{"journal_hirbovat_owner.json", func() (any, error) { return journalPage(ctx, f.db, journal(owner, nil)) }, false},
		{"journal_hirbovat_types_viewer.json", func() (any, error) {
			return journalPage(ctx, f.db, journal(f.viewer(), []string{"mortalitate", "sacrificare", "vanzare"}))
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			res, err := tc.build()
			if err != nil {
				t.Fatal(err)
			}
			if p := nullContainers(res); len(p) > 0 {
				t.Errorf("null lists at %q", p)
			}
			got := normalise(t, res, f.tokens)
			if tc.viewer {
				found, err := priceFields(got)
				if err != nil {
					t.Fatal(err)
				}
				if len(found) > 0 {
					t.Errorf("a viewer response carries prices %q", found)
				}
			}
			compareGolden(t, filepath.Join("farms", tc.file), got)
		})
	}

	// T9 criterion 4: the summary's latest is the Jurnal's page 1 (15 rows).
	t.Run("journal page 1 is the summary's latest", func(t *testing.T) {
		j, err := farms.BuildJournal(ctx, f.db, journal(owner, nil))
		if err != nil {
			t.Fatal(err)
		}
		s, err := farms.BuildSummary(ctx, f.db, f.input(owner, f.hirbovat))
		if err != nil {
			t.Fatal(err)
		}
		jb, err := httpx.Marshal(j.Rows)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := httpx.Marshal(s.Latest)
		if err != nil {
			t.Fatal(err)
		}
		if len(j.Rows) != 15 || j.NextCursor == nil || string(jb) != string(sb) {
			t.Errorf("Jurnal page 1: %d rows, nextCursor %v; equal to latest: %v", len(j.Rows), j.NextCursor, string(jb) == string(sb))
		}
	})
}
