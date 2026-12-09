---
name: project-review-patterns
description: Recurring correctness checks and clean areas seen in Impex Line backend milestone reviews (M8)
metadata:
  type: project
---

M8 review (alerts, home, farm summary alerts): code was clean on the main paths; no critical/major found.

Patterns worth re-checking in later milestones:
- Rule parity: alert rules in `internal/alerts` are meant to equal the tile lamps in `farms/summary.go`
  (tileSection, feedOff, layBelow). The feed alert adds a `HasBirds` filter the tile lamp does not have
  (arrival or emptying day with a typed g off guide shows a lamp but no alert).
- Chunked reads (`readLay`, 28-day chunks of `periodtable.ReadDays`) are only exercised by seeded data inside
  one chunk; the multi-chunk and cycle-start-bound branches have no test.
- `omitzero` on `*num.Num` is safe (Num has no IsZero), so a 0 value is kept.
- `v != ViewFarm` on the `alerts.View` interface is safe (different dynamic types, no panic).
- `feed_allocation_uq` makes the lateral join in `AlertsSectionWindow` one row per day, so the window sum is exact.
- `TZ=Pacific/Auckland go test -run 'TestForFarm|TestSectionWindow' ./internal/alerts/` passes (TZ independent).
