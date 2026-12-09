---
name: m7-review-patterns
description: M7 spec review round 1 (Transfer, Vânzare, ReconcileCycles, manual cycle, guide change, D201): what matched the plan and where gaps hid
metadata:
  type: project
---

M7 round 1 (2026-12-09): every T1–T16 criterion had a named test; re-run here: TestConcurrent* (-race -count=20, 38 s), TestGolden (36 pass / 2 skip), TestBoardM7*, TestJSONGoldenM7*, TestM7GoldenFiles*. Docker testcontainers work for reviewers without the lead's :55439 DB (`TZ=UTC go test -p 1 ...`). Gaps were edge/doc only:
- The plan's T15 says "remove 'comes with M7'" in SPEC §6.1 (line ~507) and §11.8 (concurrency paragraph, "Test (2) ... come with M7"); the builder added new *(proposed, M7)* paragraphs but left the old sentences, so SPEC contradicts itself. Grep SPEC for "with M7" / "comes with" at each milestone.
- NOTES-verify entries written by T15 in parallel with T14 stay stale ("status: open (T14 owns the run)"). Parallel doc tasks lag the test tasks they describe.
- Contract "no null array in any new response" is asserted only for the sale 201 and the two forms; transfer 201, cycle 201, guide PATCH and entry read of transfer/sale rely on goldens (dry runs only) or shared structs.
- Seeded form tests cover Hîrbovăț (sale form) but not Telița's empty-farm sale form (same pattern as M3).
- Planner's file names (transferform.go, saleform.go) differ from built (moveform.go): harmless.
- Plan-listed seed assumption proved wrong and was recorded: 28.02 Telița→Hîrbovăț ♀ 4 383 is multi-pair, so S16 runs on a hand-built fixture.

**Why:** plan criteria are mirrored by tests, so gaps hide in SPEC cleanup instructions and NOTES wording.
**How to apply:** at M8+ grep SPEC for "with M\d" leftovers and NOTES-verify for "status: open" before reading code.

Related: [[m6-review-patterns]], [[recurring-spec-gaps]].
