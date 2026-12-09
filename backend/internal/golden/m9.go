package golden

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
)

// M9 cross-checks (plan M9 T16): two figures the M9 routes recompute are read
// the way those routes do, to be compared with the golden rows that own them
// (golden 23 and golden 32). They are not rows of their own (TestGolden stays
// 37 pass, 1 skip).

// ProductionPeak is the Producție report's "Vârf de ouat" stat of the golden
// farm's open cycle as the owner sees it (reports.BuildProduction, the default
// query), as golden 23's PeakLay: the SAPT of the readout point that holds
// the stat's value, and the value at 1 dp. Eggs and HenDays are not on the
// stat and stay zero.
func ProductionPeak(ctx context.Context, env Env) (PeakLay, error) {
	farm, err := FarmID(ctx, env.DB)
	if err != nil {
		return PeakLay{}, err
	}
	res, err := reports.BuildProduction(ctx, env.DB, reports.ProductionInput{
		Principal: auth.Principal{Name: "Proprietar", Role: auth.Owner},
		Query:     reports.ProductionQuery{FarmID: &farm},
		Today:     AsOf, Now: Now,
	})
	if err != nil {
		return PeakLay{}, err
	}
	var stat *reports.ProductionStat
	for i := range res.Stats {
		if res.Stats[i].ID == reports.StatPeakLay {
			stat = &res.Stats[i]
		}
	}
	if stat == nil || stat.Value == nil || res.Readout == nil {
		return PeakLay{}, fmt.Errorf("the Producție report has no %s stat or readout", reports.StatPeakLay)
	}
	for _, p := range res.Readout.Series {
		if p.Value != nil && p.Value.Decimal().Equal(stat.Value.Decimal()) {
			return PeakLay{Sapt: p.Sapt, Lay: numFixed(stat.Value, 1)}, nil
		}
	}
	return PeakLay{}, fmt.Errorf("no readout point holds the %s value %s", reports.StatPeakLay, stat.Value.Decimal())
}

// CompareTelitaWeighing is calc.CompareWeight (the Cântărire form's and the
// Introdus azi row's comparison) on the imported ♀ weighing of Telița H1 on
// 24.02.2026, as golden 32's Weighing: the average, the guide of SAPT − 1,
// the difference (1 dp) and the status.
func CompareTelitaWeighing(ctx context.Context, env Env) (Weighing, error) {
	section, err := sectionOf(ctx, env.DB, weighFarm, weighSection)
	if err != nil {
		return Weighing{}, err
	}
	var (
		farm uuid.UUID
		avg  decimal.Decimal
	)
	if err := env.DB.QueryRow(ctx, `select farm_id, avg_weight_g from weighing where section_id = $1 and date = $2 and sex = 'F'`,
		section, weighDay).Scan(&farm, &avg); err != nil {
		return Weighing{}, fmt.Errorf("the %s weighing of %s %s: %w", weighDay, weighFarm, weighSection, err)
	}
	cycles, err := calc.FarmCycles(ctx, env.DB, farm)
	if err != nil {
		return Weighing{}, err
	}
	for _, c := range cycles {
		if c.StartDate.After(weighDay) || (c.EndDate != nil && c.EndDate.Before(weighDay)) {
			continue
		}
		if c.Guide == nil {
			return Weighing{}, fmt.Errorf("the cycle of %s has no guide", weighFarm)
		}
		sapt := calc.SAPT(c.Age, weighDay)
		weeks, err := calc.ReadGuideWeeks(ctx, env.DB, c.Guide.ID, sapt-1, sapt-1)
		if err != nil {
			return Weighing{}, err
		}
		settings, err := calc.ReadAppSettings(ctx, env.DB)
		if err != nil {
			return Weighing{}, err
		}
		cmp := calc.CompareWeight(avg, sapt, &weeks, dbq.SexF, settings.ToleranceWeightPct)
		out := Weighing{Section: weighSection, Sex: string(dbq.SexF), Date: weighDay.String(), AvgG: fixed(&avg, 0),
			GuideG: fixed(cmp.GuideG, 0), DiffPct: fixed(cmp.DiffPct, 1)}
		if cmp.Status != nil {
			out.Status = *cmp.Status
		}
		return out, nil
	}
	return Weighing{}, fmt.Errorf("%s has no cycle on %s", weighFarm, weighDay)
}
