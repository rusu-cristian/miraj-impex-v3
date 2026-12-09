package calc

import (
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/shopspring/decimal"
)

// WeightComparison is a weighing against the guide (§5.10, D157). Guide, diff
// and status are nil when there is nothing to compare with (no guide, SAPT 1,
// no body weight in the guide row).
type WeightComparison struct {
	Sapt      int
	GuideWeek int // SAPT − 1: the guide's weight is at the end of that week
	GuideG    *decimal.Decimal
	DiffPct   *decimal.Decimal // full precision; callers round once
	Status    *Status
}

// CompareWeight compares the average weight avg (g) of a weighing in week sapt
// with the guide's body weight at the end of week sapt − 1. The status is
// Abatere when |diff| > tolPct, else InNorma, the same rule as the Greutate
// table.
func CompareWeight(avg decimal.Decimal, sapt int, weeks *GuideWeeks, sex dbq.Sex, tolPct decimal.Decimal) WeightComparison {
	c := WeightComparison{Sapt: sapt, GuideWeek: sapt - 1}
	if weeks == nil || c.GuideWeek < 1 {
		return c
	}
	c.GuideG = weeks.BodyWeightG(c.GuideWeek, sex)
	c.DiffPct = DeviationPct(&avg, c.GuideG)
	if st, ok := StatusOf(c.DiffPct, tolPct); ok {
		c.Status = &st
	}
	return c
}
