package calc

import (
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/shopspring/decimal"
)

func TestCompareWeight(t *testing.T) {
	d := decimal.RequireFromString
	dp := func(s string) *decimal.Decimal { v := d(s); return &v }
	guide := func(week int, g *decimal.Decimal) *GuideWeeks {
		w := GuideWeeks{week: PerSex[*GuideCells]{F: &GuideCells{BodyWeightG: g}}}
		return &w
	}
	tol := d("5")
	abatere, inNorma := Abatere, InNorma

	tests := []struct {
		name      string
		avg       string
		sapt      int
		weeks     *GuideWeeks
		guideWeek int
		guideG    string // "" = nil
		diff2dp   string
		status    *Status
	}{
		{"golden 32 Telița H1 F", "2553", 21, guide(20, dp("2370")), 20, "2370", "7.72", &abatere},
		{"exactly +5 % is in norma", "2625", 21, guide(20, dp("2500")), 20, "2500", "5", &inNorma},
		{"just over -5 % is abatere", "2374", 21, guide(20, dp("2500")), 20, "2500", "-5.04", &abatere},
		{"no guide", "2553", 21, nil, 20, "", "", nil},
		{"SAPT 1 has no week 0", "40", 1, guide(0, dp("40")), 0, "", "", nil},
		{"guide row without body weight", "2553", 21, guide(20, nil), 20, "", "", nil},
		{"guide week missing", "2553", 21, guide(5, dp("500")), 20, "", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CompareWeight(d(tt.avg), tt.sapt, tt.weeks, dbq.SexF, tol)
			if got.Sapt != tt.sapt || got.GuideWeek != tt.guideWeek {
				t.Fatalf("sapt/week = %d/%d", got.Sapt, got.GuideWeek)
			}
			if tt.guideG == "" {
				if got.GuideG != nil || got.DiffPct != nil || got.Status != nil {
					t.Fatalf("want nil guide, diff, status; got %+v", got)
				}
				return
			}
			if got.GuideG == nil || !got.GuideG.Equal(d(tt.guideG)) {
				t.Fatalf("guideG = %v", got.GuideG)
			}
			if got.DiffPct == nil || !got.DiffPct.Round(2).Equal(d(tt.diff2dp)) {
				t.Fatalf("diff = %v, want %s", got.DiffPct, tt.diff2dp)
			}
			if got.Status == nil || *got.Status != *tt.status {
				t.Fatalf("status = %v, want %v", got.Status, *tt.status)
			}
		})
	}
}
