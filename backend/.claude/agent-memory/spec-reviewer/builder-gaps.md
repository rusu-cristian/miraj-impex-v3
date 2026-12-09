---
name: builder-gaps
description: Recurring spec gaps seen in Impex Line milestone reviews (M8): where builders skip a verify item or miss a sibling test
metadata:
  type: feedback
---

- Builders record "verified in part" for plan "verify at implementation" items that need a cross-check against a second code path (M8 verify 9: ids vs prices.BuildUnpriced never compared). Check NOTES-verify for "in part" statuses.
- Route-adding tasks (T8-style) forget the route list in cmd/api/health_test.go (TestRoutesRecorded). The lead fixed it after the builder; run `go test ./cmd/api -run TestRoutesRecorded` first.
- Small DTO JSON round-trip tests (TestItemWire) slip in although the plan's budget says "DTO marshalling not tested beyond goldens": flag as minor filler.
- Bench cases for new routes may live in cmd/api/contract_test.go (BenchmarkFarmReads), not bench_test.go: do not flag a missing bench_test.go change.

**Why:** found in M8 round 1 review (2026-12-09).
**How to apply:** check these four first in later milestone spec reviews.
