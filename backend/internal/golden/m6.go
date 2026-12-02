package golden

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/textkey"
)

// M6 row (plan M6-D11, Q14): golden 32 reads the Greutate tab of the
// section view (periodtable.Build, view=section, tab=greutate) for Telița's
// H1 as the owner sees it, as of AsOf and Now, never app_today(). Telița
// has no cycle open on AsOf, so the view shows its latest cycle (Seria
// 2026), whose first page holds SAPT 21 and its one weighing day.

// The weighing golden 32 describes (§11.7).
const (
	weighFarm    = "Telița"
	weighSection = "H1"
	weighSapt    = 21
)

// weighDay is the day of golden 32's weighing (SAPT 21).
var weighDay = day(2026, time.February, 24)

// Weighing is golden 32: a section's ♀ weighing on a day as the Greutate
// day row shows it: the bird-weighted mean (whole g), the guide of SAPT − 1
// (whole g), the difference from the guide in % (1 dp) and its status.
type Weighing struct {
	Section string
	Sex     string
	Date    string
	AvgG    string
	GuideG  string // "" without a guide
	DiffPct string // "" without a guide
	Status  calc.Status
}

// weighing reads golden 32. It needs the golden farm first, so an empty
// database is an error naming it, as for every row.
func weighing(ctx context.Context, env Env) (any, error) {
	if _, err := FarmID(ctx, env.DB); err != nil {
		return nil, err
	}
	section, err := sectionOf(ctx, env.DB, weighFarm, weighSection)
	if err != nil {
		return nil, err
	}
	t, err := periodtable.Build(ctx, env.DB, periodtable.Input{
		Query: periodtable.TableQuery{View: "section", SectionID: &section, Tab: "greutate"},
		Today: AsOf, Now: Now, Farms: calc.AllFarms,
	})
	if err != nil {
		return nil, err
	}
	w, err := week(t, weighSapt)
	if err != nil {
		return nil, err
	}
	for _, d := range w.Days {
		if d.Date != weighDay {
			continue
		}
		c := cells{c: d.Cells}
		out := Weighing{
			Section: weighSection, Sex: string(dbq.SexF), Date: d.Date.String(),
			AvgG:    c.fixed(periodtable.KeyWeightF, 0),
			GuideG:  c.fixed(periodtable.KeyWeightGuideF, 0),
			DiffPct: c.fixed(periodtable.KeyWeightDiffF, 1),
			Status:  calc.Status(d.Status[periodtable.KeyWeightDiffF]),
		}
		if c.err != nil {
			return nil, c.err
		}
		return out, nil
	}
	return nil, fmt.Errorf("SAPT %d of %s %s has no weighing day %s", weighSapt, weighFarm, weighSection, weighDay)
}

// sectionOf finds the section code of the farm named farm (by its name key).
func sectionOf(ctx context.Context, db dbq.DBTX, farm, code string) (uuid.UUID, error) {
	q := dbq.New(db)
	farms, err := q.ListFarms(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("list farms: %w", err)
	}
	for _, f := range farms {
		if textkey.Key(f.Name) != textkey.Key(farm) {
			continue
		}
		secs, err := q.EntriesFarmSections(ctx, f.ID)
		if err != nil {
			return uuid.Nil, err
		}
		for _, s := range secs {
			if s.SectionID != nil && s.Code != nil && *s.Code == code {
				return *s.SectionID, nil
			}
		}
		return uuid.Nil, fmt.Errorf("%s has no section %s", farm, code)
	}
	return uuid.Nil, fmt.Errorf("no farm with the name key %q", textkey.Key(farm))
}
