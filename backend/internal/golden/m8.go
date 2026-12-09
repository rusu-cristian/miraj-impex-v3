package golden

import (
	"context"
	"fmt"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
)

// M8 row (plan M8 T9): golden 34 reads the Lipsesc date rows (§5.11) of
// every farm as of AsOf and Now, never app_today(), through the alert set of
// each farm (alerts.ForFarm), as a manager sees them (the rows carry no lock).

// MissingRow is one row of Lipsesc date: a section's missing entry on a day.
type MissingRow struct {
	Farm    string
	Section string
	Entry   string
	Sex     string // Hrană zilnică only
	Date    string
}

// missingRows reads golden 34 in farm and tree order.
func missingRows(ctx context.Context, env Env) (any, error) {
	if _, err := FarmID(ctx, env.DB); err != nil {
		return nil, err
	}
	list, err := dbq.New(env.DB).ListFarms(ctx)
	if err != nil {
		return nil, fmt.Errorf("list farms: %w", err)
	}
	out := []MissingRow{}
	for _, f := range list {
		set, err := alerts.ForFarm(ctx, env.DB, alerts.Input{Farm: alerts.FarmRef{ID: f.ID, Name: f.Name}, Today: AsOf, Now: Now})
		if err != nil {
			return nil, err
		}
		for _, r := range set.MissingRows(auth.Manager) {
			row := MissingRow{Farm: r.Farm.Name, Section: r.Section, Date: r.Date.String()}
			switch r.Form {
			case alerts.FormDaily:
				row.Entry = "Zilnic"
			case alerts.FormFeedDaily:
				row.Entry = "Hrană zilnică"
			default:
				return nil, fmt.Errorf("missing row of %s has the form %q", r.Section, r.Form)
			}
			if r.Sex != nil {
				row.Sex = string(*r.Sex)
			}
			out = append(out, row)
		}
	}
	return out, nil
}
