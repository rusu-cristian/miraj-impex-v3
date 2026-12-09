---
name: m9-review-patterns
description: M9 spec review round 1 (Cântărire, Introdus azi, Istoric, Producție, export): code and tests matched T1-T16; gaps were SPEC text not written and stale NOTES/SPEC leftovers
metadata:
  type: project
---

M9 round 1 (2026-12-09): build, `make lint`, full `go test -p 1 ./...` (31 pkgs ok), `TestGolden` 37 pass / 1 skip all reproduced; import checks (history, periodtable/reports vs export) print nothing; no new migration; excelize only in internal/export. Per-criterion tests exist for T3-T14 (weighing create/form/update, today, history, export, production, contract, goldens).

Gaps found (same family as M7):
- Plan T15 criterion 6 lists ~10 SPEC sections to write (§6.9 W1 rule, §7.4, §7.8 form-state and Introdus azi shapes, §7.10 manager scope/labels/chips/paging, §7.11 envelope + growth-farm 400, §7.14 per-route sheets, §13 SEC-3). The builder added only short *(proposed, M9)* bullets and the old one-line route descriptions stayed. When reviewing a milestone, diff SPEC.md against that list item by item.
- Stale leftovers again: SPEC §7.7 still says "`weighing` is a link until M9" (the plan said to drop it); NOTES-verify "Weighing comparison vs the Greutate table" still `status: open` while SPEC says it is closed; SPEC "No M9 question is open" while review-at-end has open user items.
- T6 criterion "the Greutate table and the Jurnal show the new row" has no assertion (weighing_seeded_test.go only checks DB rows, audit, live event, replay).
- Lead-ruled deviation recorded only in review-at-end/status: Q21 growth farm on `/api/export/production` is 400 (plan said 422); Q16 400 on the report.
- go.mod moved testify indirect -> direct (tidy; alerts tests from M8 import it): harmless.

**Why:** code and test coverage are reliable in this project; the unproven or unfinished parts are documentation deliverables.
**How to apply:** at M10+ start with SPEC/NOTES checklist (grep "until M\d", "status: open", plan's SPEC list) before reading code.

Related: [[m7-review-patterns]], [[recurring-spec-gaps]].
