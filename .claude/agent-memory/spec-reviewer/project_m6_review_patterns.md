---
name: m6-review-patterns
description: M6 spec review round 1 (Păsări/Hrană/Greutate/Producție tabs, charts, section pages, Jurnal): what matched the brief and the deviations builders took
metadata:
  type: project
---

M6 round 1 (2026-12-02): every T1–T13 criterion had a named test or golden. Re-run here: TestGolden 36 pass / 2 skip, TestBoardFigures*, TestJSONGolden*, TestRegistry, TestGoldenRows*, TestSeedDev* all green. 28 D11 JSON files present (21 periodtable, 7 farms), no null array-typed key, no price key in viewer files. Routes and §3.3 matrix rows match the plan exactly. Findings were minor only:
- Builders keep a grep-based check clean by moving the oracle SQL into `testdata/*.sql` (`go:embed`), e.g. `periodtable/testdata/dense_alive.sql` for the ARC-6 grep. Not recorded in NOTES-verify. Check the ARC-6 grep's wording against the plan's own criterion that requires the oracle.
- ARC-4 was batched per panel (one leaf query per panel) while the plan's T11 criterion 3 says "over the series' farms". The reason is in NOTES-verify (transfer-edge netting); the result is inside budget (p95 179 ms).
- SPEC edits to existing lines (§3.3 matrix row, §7.4 Performance, §7.5 sale-row sentence, §7.6 "Latest records") are tagged with the Q number but not *(proposed)*. New text is tagged.
- The planner's counts can be wrong: the plan said 19 Jurnal rows in the 12.11–18.11 window, the builder found 18 and recorded it. Check planner-supplied counts against the code, and record the correction in the ledger.

**Why:** the plan's acceptance criteria are mirrored by tests, so gaps appear at the edges (grep-based checks, SPEC markers, documented deviations), as in M4 and M5.
**How to apply:** for M7 onward, grep the new files for oracle SQL outside `*.go`, compare each "batched over X" or "one query over Y" phrase with the code, and grep added SPEC lines that lack "proposed". Cross-check planner counts and figures against code and extracts before relying on them.

Related: [[project-review-patterns]], [[m5-review-patterns]], [[recurring-spec-gaps]].
