---
name: m7-review-patterns
description: M7 (transfer, sale, cycles) review - what held up, the farmAfter cross-farm trap, reviewer probe limits
metadata:
  type: project
---

M7 round 1: the ledger.PlanCycles planner, ascending farm lock order (LockFarms sorts by bytes) and the opening-balance callers (all pass the cycle start) held up under static walk-through.

Recurring trap: `rowFigures.farmAfter()` sums the move over ALL pairs, so a cross-farm transfer nets to 0 and `alive` is unchanged and wrong. The update paths use `f.farmMoved(e.FarmID)` (filters by sectionFarm). The removal paths (delete.go, restore.go, undo.go) use farmAfter. Any new helper that sums `birds.move` must filter by the entry's farm.

**Why:** a kind that touches two farms breaks single-farm assumptions in shared figure helpers.
**How to apply:** when a milestone adds a multi-farm kind, grep every `farmAfter()` / `birds.move` use and check which farm the response speaks about.

Reviewer sandbox: a hook blocks writes (even scratchpad and /tmp) so probe tests are impossible; cap confidence at about 70 for static findings. See [[bug-patterns]].
