package series

import (
	"context"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
)

// HomeTrack is the series track of GET /api/home (§7.7, M8 Q11): the series,
// its week today (null for a closed series) and the lanes of the caller's
// farms.
type HomeTrack struct {
	Series struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	} `json:"series"`
	SaptToday *int `json:"saptToday"`
	Track
}

// BuildTrack builds the track of in.SeriesID for in.Principal: the same reads
// as BuildPage (series, farms, cycles, transfer links) without the panels,
// placement and alive count. ErrSeriesNotFound as BuildPage. Run it in the
// caller's snapshot.
func BuildTrack(ctx context.Context, db dbq.DBTX, in Input) (HomeTrack, error) {
	td, err := readTrackData(ctx, db, in)
	if err != nil {
		return HomeTrack{}, err
	}
	s := td.series
	age := calc.SeriesAge{PlacementDate: s.PlacementDate, AgeAtPlacementDays: int(s.AgeAtPlacementDays)}
	res := HomeTrack{Track: Track{Lanes: []Lane{}, Today: in.Today}}
	res.Series.ID, res.Series.Name = s.ID, s.Name
	if s.Status == dbq.SeriesStatusActive {
		sapt := calc.SAPT(age, in.Today)
		res.SaptToday = &sapt
	}
	for _, f := range td.farms {
		if f.Visible {
			res.Lanes = append(res.Lanes, lane(f, td.cyclesByFarm[f.ID], td.transfers, s.Name, age, in.Today))
		}
	}
	return res, nil
}
