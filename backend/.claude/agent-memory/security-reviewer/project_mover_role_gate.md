---
name: mover-role-gate
description: Trust boundary for Transfer and Vânzare (move kinds) in backend/internal/entries - role and farm checks per path
metadata:
  type: project
---

Transfer and Vânzare are manager/owner only. `checkMover(p, farmIDs...)` (sale.go) is the role + farm check; `checkMoverKind(tx)` (delete.go) applies it inside planRemoval (delete and undo of create), planRestore and planUndoMove (undo of an update) for kinds transfer and sale. Without it a vet who authored one the same day passed `allowOwnAction` / `Editable`.

**Why:** author-on-creation-day rules (Allow) are not role rules; a demoted or wrong-role author would otherwise keep rights over a move.

**How to apply:** when a new entry kind or a new removal/restore/undo path appears, check that the kind-level role gate is on it. PUT paths (updateTransfer, sale update) check the body's section farms before validation echoes any code. Zilnic kinds are unaffected by checkMoverKind. Round 2 of M7 found all resolved; SEC-3 (buyer/note in audit snapshots for vet/viewer) accepted as an M9 Istoric follow-up.
