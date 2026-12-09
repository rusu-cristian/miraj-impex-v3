---
name: trust-boundaries-m9
description: M9 trust map: GET /api/audit (history pkg), xlsx exports, Producție report, weighing form/save/PUT, entries/today; mapped at the M9 round 1 review (2026-12-09)
metadata:
  type: project
---

Mapped in the M9 security review (round 1, uncommitted tree on 8a97218). Verify paths before citing.

- **Audit (`internal/history`).** Handler and service both refuse non-owner/manager before parsing; manager scope is SQL-side (`farm_ids && farms`, minus setup/series/user actions); `farmId` outside a manager's farms is 403, unknown farm for the owner 404, `entryId` not visible 404 (HistoryEntryHead checks farm or peer farm). Cursor is unsigned base64 "at|id", tampering only moves the keyset position inside the scoped WHERE. `types` is allowlisted, `limit` capped 100. Rows never select old_values/new_values; `changes`, `reason` (Motiv) and `voiceTranscript` go to manager and owner only. Multi-farm audit rows (transfer) show the peer farm name to a manager of one farm only (M2 peer-farm precedent, minor).
- **Exports (`internal/export`).** `authed.Append(RequireRole(Viewer, Manager, Owner))` (vet 403). Prices: page export `Prices = owner||manager`; feed export lei and Cost sheet only when `seesPrices`; production has no lei. Farm checks: `CanSeeFarm` on farmId, section/series views rely on periodtable.Build `Farms` filter (same as GET /api/table). Cells: strings go through excelize StreamWriter `setCellValue` as `inlineStr` (no formula parse unless `Cell.Formula` is set, which the package never does), so "=..." user text stays text. File name is `fileWord`: ASCII [A-Za-z0-9-] only, so no header injection. `sendFile` logs route and err only.
- **Weighing.** `GET /api/forms/weighing` and `POST /api/entries/weighing` use `checkWriter` (vet/manager/owner + CanSeeFarm) before any read; section ids validated against the farm's own `SaleSections` refs; PUT uses `checkWriter` + `allowUpdate`. `GET /api/entries/today` is `checkWriter` (viewer 403) and filtered by `created_by = caller`; no lei.
- **Matrix.** `cmd/api/matrix_test.go` has rows for all new routes (audit, today, weighing, three exports).

**How to apply:** later milestones (M10 placement, users admin) must keep owner-only user/password audit rows out of the manager audit scope (the action list in history.sql is a hard-coded NOT IN, add new owner-only actions there). See [[trust-boundaries-m7]].
