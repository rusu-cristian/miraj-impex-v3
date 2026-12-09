---
name: trust-boundaries-m7
description: M7 additions to the Impex Line backend trust map: transfer and sale creates/forms/PUTs, manual cycle POST, guide PATCH, Reconcile cycle audit/events; mapped at the M7 round 1 review (2026-12-09)
metadata:
  type: project
---

Mapped in the M7 security review (round 1, base 9e25ef6). Verify paths before citing.

- **Roles.** `POST /api/entries/{transfer,sale}`, `GET /api/forms/{transfer,sale}` and the PUT of those kinds use `checkMover` / `checkDeliveryWriter` (entries/sale.go, delivery.go): manager and owner, then `CanSeeFarm` per farm. Order in the handlers: decode, role, section refs, farms visible, Validate (level 1), service. Transfer needs BOTH farms visible. `POST /api/farms/{id}/cycles` and `PATCH /api/cycles/{id}/guide` sit on `authed.Append(RequireRole(Manager, Owner))` (farms/cycle_new.go, cycle_guide.go); farm check via `checkCycleWriter` / `CanSeeFarm` on the cycle's farm after one pre-lock read. Matrix rows exist in cmd/api/matrix_test.go and pass (936 subtests).
- **Entry ids.** `checkEntryHead` (change.go) and `BuildEntryRead` check every farm of the entry incl. `peer_farm_id`; a single-farm user gets FARM_FORBIDDEN on a cross-farm transfer.
- **SQL.** `TransferInsertBirdEvents` / `SaleInsertBirdEvents` take farm and section ids from server-side refs (never from the body) via `jsonb_to_recordset`; all sqlc, no dynamic SQL.
- **Data in answers.** Sale `buyer` and `note` are free text (120/500, trimmed) returned by GET /api/entries/{id} to any role that sees the farm (vet/viewer too, M5 Q10 precedent) and written to audit new_values/old_values (M9 Istoric must decide on them). No prices anywhere in the M7 kinds. No slog calls in the M7 files.
- **Cycle audit/events.** `Tx.Reconcile` writes system audit rows (no user_id) per cycle change plus live events with farmId/seriesId; `transfer.created` payload names both farms and both section codes (delivered per farm: a future live stream must filter, see M2 peer-farm acceptance).
- **Known weak spots (minor).** Update path reads `TransferRefs` for request-supplied section ids before checking their farms, so `NotAnInteger(from.Code, ...)` can name a foreign section code (needs the UUID). Delete/undo of a transfer/sale is gated by `Actions` (author same day, any of vet/manager/owner), not by kind: a manager demoted to vet the same day could delete their own transfer/sale. Series for a manual cycle is not scoped to the caller's farms (UUID needed).

**How to apply:** for later milestones, check new kinds' DELETE/undo role gates, keep buyer/note out of non-manager audit readers (M9), filter live payloads by farm. See [[review-findings-log]] and [[trust-boundaries-m6]].
