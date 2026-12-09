---
name: review-findings-log
description: Security findings raised per milestone review of the Impex Line backend, to avoid repeats and track follow-ups
metadata:
  type: project
---

- M3 (from SPEC §4.11 note): SEC-1 request_replay key reuse across users/routes, fixed (409 ALREADY_ENTERED only to the creator, else STALE).
- M5 round 1 (2026-11-28): approve. Minors: SEC-1 no test that GET /api/entries/{id} of a *priced* delivery hides price from vet/viewer (fixture delivery unpriced); SEC-2 undo/restore authz is "own latest audit row" only, does not re-check the role right the original action needed (demoted user edge).
- M5 round 2 (2026-11-28): SEC-1 and SEC-2 resolved (priced Telița delivery in matrix fixture + TestEntryReadPricedDeliveryHasNoPrice; TestUndoRestoreNeedCurrentRights). Approve, no new findings.
- M6 round 1 (2026-12-02, reviewer SEC): no critical or major. Scope of the review: /api/table views and /api/charts, section page and summary, Jurnal, leaf SQL template, price gating. One minor: Jurnal cursor instant is not range-checked (a forged cursor can give a 500 instead of 400; no data exposure). Prices, farm scoping, vet 403 and parameter validation checked clean. Tests not run (static review only). See [[trust-boundaries-m6]].
- M6 round 2 (2026-12-02, reviewer SEC): SEC-1 (cursor instant range) resolved; `TestJournalCursor` and `TestJournalHandler` pass against the local test DB. Upper bound is the cycle-end sentinel 9999-12-31 (lead's change from the brief's 2200), so a real NextCursor from an end mark still parses. Approve, no new findings.
- M7 round 1 (2026-12-09, SEC): no critical or major; three minors (foreign section code via update refs, delete/undo of transfer/sale gated by author-day not by kind role, buyer/note readable by vet/viewer and stored in audit). See [[trust-boundaries-m7]].
- Accepted by plan (do not re-raise): vet/viewer may GET any served entry on own farms incl. delivery kg/note (M5 Q10); vet past-day Zilnic form returns data with lockedReason (Q2); 403 vs 404 existence oracle on entry ids (UUIDv4); M6: the Jurnal's transfer rows name the peer farm (extends M2 SEC-1); Jurnal/latest show the author and corrector's name to viewers (M5 precedent).

**Why:** keeps rounds consistent and stops re-raising decided items.
**How to apply:** check here before raising; in M9 (Istoric) verify audit snapshots' delivery prices are stripped for any non-owner/manager reader. See [[trust-boundaries]].
