package entries

import (
	"context"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// inflowRefusal is the §6.1 refusal of an inflow (a transfer's În, a sexing
// error lowered) whose count goes below 0 (M7-D4, Q9): typed is the value the
// change keeps, the least it may hold is typed − MinAliveEnd (Refusal.Min).
// When the pair's first negative day is after the entry date and a sale took
// birds from the pair that day, the field and the banner name the sale ("…
// vânzarea din 14.11.2026 a scos 2 691 găini din H7.2 …", the S16 board);
// otherwise the Corectează field sentence and the §6.1 banner. farmName is the
// inflow section's farm. The refusal's Field is the sex; the caller puts the
// request path in front of it.
func inflowRefusal(ctx context.Context, tx *ChangeTx, n ledger.Negative, typed int, farmName string, action messages.CountAction) (httpx.Refusal, string, error) {
	least := typed - n.MinAliveEnd
	sold := 0
	if n.FirstDate.After(tx.Entry.Date) {
		s, err := ledger.SoldOn(ctx, tx.Tx, n.SectionID, n.Sex, n.FirstDate)
		if err != nil {
			return httpx.Refusal{}, "", err
		}
		sold = s
	}
	var msg, banner string
	if sold > 0 {
		msg = messages.InflowBoundSale(n.Code, n.Sex, typed, n.FirstDate, sold, least)
		banner = messages.NegativeBannerSale(action, farmName, n.Code, n.Sex, n.MinAliveEnd, n.FirstDate, n.LastDate, tx.Today)
	} else {
		msg = messages.InflowBound(n.Code, n.Sex, typed, n.LastDate, n.MinAliveEnd, tx.Today, least)
		banner = messages.NegativeBanner(action, n.Code, n.Sex, n.FirstDate, n.FirstAliveEnd, n.TodayAliveEnd, tx.Today)
	}
	first, last, low, most := n.FirstDate, n.LastDate, n.MinAliveEnd, least
	return httpx.Refusal{
		Field: string(n.Sex), SectionCode: n.Code, Sex: string(n.Sex), Min: &most,
		FirstNegativeDate: &first, LastNegativeDate: &last, MinAliveEnd: &low, Message: msg,
	}, banner, nil
}
