---
name: m9-review-patterns
description: M9 (weighing, Istoric, export, Introdus azi) review outcome: what held up and the minor spots to re-check next time
metadata:
  type: project
---

M9 round 1: no critical or major bug found; targeted tests (entries, history, export, calc, reports, periodtable, farms, home) passed.

Held up: weighing save/update/delete/undo/restore (same runner and lock order as other kinds, `EntrySoftDeleteRows` takes `WeighingIds`, row-count check against `snapshotRows` includes Weighings), history keyset cursor on `(at desc, id desc)`, `calc.CompareWeight` (guide week = SAPT - 1), export column/format mapping, `BuildToday` visibility (author + day window, viewer 403).

Minor spots worth re-checking in later rounds:
- `export/feed.go` `sheetName` truncates to 31 chars; two farms with a long shared prefix can collide (excelize errors or overwrites).
- `farms/journal_names.go` calls `entries.EntryServable` per transfer/migration/placement row: N+1 queries, performance only.
- `weighingExisting` uses `Served(kind)` while Jurnal uses `EntryServable`; they agree today, but keep them in sync when adding a kind.

**Why:** these are the places a new kind or a long name would break first.
**How to apply:** when a later milestone adds an entry kind, grep `Served(` and `EntryServable(` and the `EntrySoftDeleteRows` id lists for the new kind.
