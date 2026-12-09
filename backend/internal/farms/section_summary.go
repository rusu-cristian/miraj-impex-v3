package farms

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// BuildSectionSummary builds GET /api/sections/{id}/summary (§7.6, plan
// M6-D10, Q12, proposed) on db: BuildSummary's pipeline on the section's
// scope instead of the farm, for a cycle of the section's farm. A hall sums
// its compartments; a compartment's egg figures (the lay readout and
// layToday) are its hall's and name it (`hall`, Q5). The readout series and
// the stats are the scope's: alive with its §5.5 base ("arrivals", from
// outside the scope) and its sales, cumMortality over that base, its latest
// weighing, its feed g today and, for a laying cycle, its lay today. Tiles
// are [], feedDaysLeft is absent (a farm figure), alerts are the section's lay, feed and missing
// items for an open cycle today (M8, Q6) and
// latest are the Jurnal rows touching the section. It does not check the
// caller's access (the service does, on the section's farm). Its errors are
// BuildSummary's, and ErrSectionNotFound for a missing section.
func BuildSectionSummary(ctx context.Context, db dbq.DBTX, in SectionInput) (SummaryResponse, error) {
	sec, err := loadSection(ctx, db, in.SectionID)
	if err != nil {
		return SummaryResponse{Stats: []Stat{}, Tiles: []Tile{}, Alerts: []alerts.Item{}, Latest: []JournalRow{}}, err
	}
	return buildSummary(ctx, db, in.farmInput(sec.farmID), &sec)
}

// SectionSummary is the section summary of sectionID for p (§7.6): the
// cycle cycleID of the section's farm (nil: the default one) over period
// (zero: the whole cycle). Errors are those of SectionPage, plus 400
// VALIDATION on `period` as the farm summary's.
func (s *Service) SectionSummary(ctx context.Context, p auth.Principal, sectionID uuid.UUID, cycleID *uuid.UUID, period calc.Period) (SummaryResponse, error) {
	now := s.clock.Now()
	today := timex.DayOf(now)
	in := SectionInput{Principal: p, SectionID: sectionID, CycleID: cycleID, Period: period, Today: today, Now: now}
	var res SummaryResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) error {
		sec, err := s.sectionFor(ctx, tx, p, sectionID)
		if err != nil {
			return err
		}
		res, err = buildSummary(ctx, tx, in.farmInput(sec.farmID), &sec)
		return err
	})
	switch {
	case err == nil:
		return res, nil
	case errors.Is(err, calc.ErrIntervalFuture):
		return SummaryResponse{}, httpx.Validation(httpx.Issue{
			Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.IntervalInFuture(period.To, today),
		})
	case errors.Is(err, calc.ErrPeriod):
		return SummaryResponse{}, httpx.Validation(httpx.Issue{
			Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.InvalidData(),
		})
	}
	return SummaryResponse{}, sectionError(p, err)
}
