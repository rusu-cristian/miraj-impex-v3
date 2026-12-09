package farms

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Farm card states (M8, Q10).
const (
	CardOpen  = "open"  // a cycle is open
	CardEmpty = "empty" // no open cycle, a past one
	CardNone  = "none"  // the farm never had a cycle
)

// FarmCard is one farm of Acasă (§7.7, M8, proposed): its open cycle with the
// key stats, or its empty state. Guide is null for a farm without one.
type FarmCard struct {
	Farm  CardFarm    `json:"farm"`
	Guide *GuideRef   `json:"guide"`
	State string      `json:"state"` // CardOpen | CardEmpty | CardNone
	Cycle *CardCycle  `json:"cycle"` // the open cycle; the latest one when empty; null for none
	Stats []Stat      `json:"stats"` // alive, layToday | weight, cumMortality; [] without an open cycle
	Empty *EmptyState `json:"empty"` // null while a cycle is open
}

// CardFarm is the farm of a FarmCard.
type CardFarm struct {
	ID   uuid.UUID     `json:"id"`
	Name string        `json:"name"`
	Type auth.FarmType `json:"type"`
}

// CardCycle is the cycle of a FarmCard, as a TrackCycle without the
// inferred-start flag.
type CardCycle struct {
	ID        uuid.UUID  `json:"id"`
	Series    string     `json:"series"`
	StartDate timex.Day  `json:"startDate"`
	EndDate   *timex.Day `json:"endDate"`
	Open      bool       `json:"open"`
	SaptSpan  [2]int     `json:"saptSpan"`
}

// BuildFarmCard builds the Acasă card of farm in.FarmID as of in.Today (M8
// T5). The stats are BuildCycleStats of the open cycle: alive, then lay
// today (laying) or weight (growth), then cumulative mortality. A farm with
// no open cycle has no stats; its latest cycle is still named, for "Vezi
// ultimul ciclu". It does not check the caller's access. ErrFarmNotFound
// names a missing farm.
func BuildFarmCard(ctx context.Context, db dbq.DBTX, in Input) (FarmCard, error) {
	farm, err := dbq.New(db).FarmsGetFarm(ctx, in.FarmID)
	if errors.Is(err, pgx.ErrNoRows) {
		return FarmCard{}, ErrFarmNotFound
	}
	if err != nil {
		return FarmCard{}, fmt.Errorf("farms: card farm: %w", err)
	}
	cycles, err := calc.FarmCycles(ctx, db, in.FarmID)
	if err != nil {
		return FarmCard{}, err
	}
	card := FarmCard{
		Farm:  CardFarm{ID: farm.ID, Name: farm.Name, Type: auth.FarmType(farm.Type)},
		Guide: guideRef(farm.GuideID, farm.GuideName),
		State: CardNone,
		Stats: []Stat{},
		Empty: emptyState(cycles),
	}
	cycle, ok := calc.DefaultCycle(cycles) // the open one, else the latest
	if !ok {
		return card, nil
	}
	from, to := saptSpan(cycle, in.Today)
	card.Cycle = &CardCycle{
		ID: cycle.ID, Series: cycle.SeriesName, StartDate: cycle.StartDate, EndDate: cycle.EndDate,
		Open: cycle.EndDate == nil, SaptSpan: [2]int{from, to},
	}
	card.Guide = nil
	if cycle.Guide != nil {
		card.Guide = &GuideRef{ID: cycle.Guide.ID, Name: cycle.Guide.Name}
	}
	if cycle.EndDate != nil {
		card.State = CardEmpty
		return card, nil
	}
	card.State = CardOpen
	stats, err := BuildCycleStats(ctx, db, Input{Principal: in.Principal, FarmID: in.FarmID, CycleID: &cycle.ID, Today: in.Today, Now: in.Now})
	if err != nil {
		return FarmCard{}, err
	}
	second := StatWeight
	if cycle.Type(farm.Type) == dbq.FarmTypeLaying {
		second = StatLayToday
	}
	for _, id := range []string{StatAlive, second, StatCumMortality} {
		for _, st := range stats {
			if statID(st) == id {
				card.Stats = append(card.Stats, st)
			}
		}
	}
	return card, nil
}

// statID is the id of a stat item.
func statID(st Stat) string {
	switch s := st.(type) {
	case AliveStat:
		return s.ID
	case CumMortalityStat:
		return s.ID
	case WeightStat:
		return s.ID
	case FeedTodayStat:
		return s.ID
	case FeedDaysLeftStat:
		return s.ID
	case LayTodayStat:
		return s.ID
	}
	return ""
}
