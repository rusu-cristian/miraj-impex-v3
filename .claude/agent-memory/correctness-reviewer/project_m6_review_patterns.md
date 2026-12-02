---
name: m6-review-patterns
description: Correctness hotspots and what held up in the M6 round 1 review (leaf-first day query, scope rollup, Jurnal keyset, series periods, charts)
metadata:
  type: project
---

M6 round 1 (base bc6d80f, working tree, uncommitted): read-only review of the leaf query (leafsql.go), scope rollup (scope.go), tabs, charts, Jurnal (journal.sql, farms/journal*.go), section page/summary, scope readers, series period. No blocking bug found by reading; no targeted test was run (reviewers cannot write probe files, so overlays are impossible).

What held up (do not re-derive unless the code changes):
- Jurnal keyset: page 1 window (7 days), nextCursor on limit+1 rows, windowCursor = (from, -1µs, nil) excludes rows dated `from` and includes all older rows. Start marks sort at 1970 (k=0), end marks at 9999 (k high). Cursor UnixMicro round trip is exact because created_at is microsecond precision.
- Leaf query: seeds cut at [origin, from-1] and to; alive = running sum over lsd_delta with seed; alloc kg uses alive_end - delta (start of day); weighing weights use alive_end; unit rows join by unit_id = coalesce(parent_id, id).
- Rollup: EmptySince logic, base and deaths cumulate from seeds, transfer netting by scope kind (XSet for farm/series, XHall for hall/section, raw for compartment) is consistent with SectionsScopeBase.
- Hrană: tables.sql orders by name_key, id, date, so the Go "contiguous type" loop in readFarmFeed is valid. Lei note uses unpriced kg == total kg as the "every delivery unpriced" test.
- cull_reason check constraint makes the by-reason cull query equal to the leaf culls.
- weigh: unique live index on (section, date, sex), so distinct-on tie in SectionsScopeLatestWeighings cannot happen.
- Time zones: timex.DayOf and LocalTime use Chisinau; no time.Now outside timex; no time.Local.

Residuals to re-check in later milestones:
- calc.Paginate single-week path (`sapt` param) returns no Start note, so the first cycle week loaded alone is not labelled "Începutul ciclului". Pre-existing (M2), SPEC silent on that path.
- Farm view Origin uses the raw cycle start (p.cycle), while Build's table start may be the legacy-shifted TableCycle start. Harmless today because legacy cycles have no bird events; re-check if a legacy cycle ever gets bird rows.
- Series farm with two cycles of one series is one span (cumulants run across the gap). Intentional per the code comment; confirm if SPEC ever allows a second cycle per farm.
- Latest records (Rezumat, farm summary) include cycle marks by design (SPEC §7.6 says so).

How to apply: when reviewing later M6+ changes, start from the leaf query and rollup seeds (ARC-1 invariants), then the Jurnal cursor edge cases above; a change to cursor encoding or to the seed origin is the most likely place for a regression.
