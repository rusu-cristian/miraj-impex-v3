-- name: CyclesFarm :one
-- The farm a manual cycle is started on (§7.9): id, name, type and its guide (B1). No row for an unknown farm.
select f.id, f.name, f.type, f.guide_id
from farm f
where f.id = sqlc.arg(farm_id)::uuid;

-- name: CyclesOpen :one
-- The farm's open cycle (C1: at most one) with its series and the series' age parameters (§5.1). No row when the
-- farm has no open cycle.
select c.id, c.start_date, c.series_id, s.name as series_name, s.placement_date,
       s.age_at_placement_days::integer as age_at_placement_days
from cycle c
join series s on s.id = c.series_id
where c.farm_id = sqlc.arg(farm_id)::uuid
  and c.end_date is null;

-- name: CyclesLatest :one
-- The farm's latest cycle by start, open or not (§6.4 C3: the earliest day after a closed cycle). No row when the
-- farm has never had one.
select c.id, c.start_date, c.end_date
from cycle c
where c.farm_id = sqlc.arg(farm_id)::uuid
order by c.start_date desc
limit 1;

-- name: CyclesSeries :one
-- One series with its age parameters (§5.1): its status decides whether a cycle may start in it (D201, §7.9).
select s.id, s.name, s.status, s.placement_date, s.age_at_placement_days::integer as age_at_placement_days
from series s
where s.id = sqlc.arg(series_id)::uuid;

-- name: CyclesGuide :one
-- One guide: its name and type (§6.4 C5, the guide must be of the farm's type).
select g.id, g.name, g.type
from guide g
where g.id = sqlc.arg(guide_id)::uuid;

-- name: CyclesLastRecord :one
-- The latest date in [from, to] of a live record of the farm (§6.4 C3): a bird count, an egg count, a feed
-- allocation or a weighing, each on a live entry. No row when there is none. Filters by farm and date through the
-- partial indexes; it reads no dense view (ARC-6).
select r.d as last_date
from (
  select b.date as d
  from bird_event b
  join entry e on e.id = b.entry_id
  where b.farm_id = sqlc.arg(farm_id)::uuid
    and b.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
    and b.deleted_at is null and e.deleted_at is null
  union all
  select x.date
  from egg_production x
  join entry e on e.id = x.entry_id
  where x.farm_id = sqlc.arg(farm_id)::uuid
    and x.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
    and x.deleted_at is null and e.deleted_at is null
  union all
  select f.date
  from feed_allocation f
  join entry e on e.id = f.entry_id
  where f.farm_id = sqlc.arg(farm_id)::uuid
    and f.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
    and f.deleted_at is null and e.deleted_at is null
  union all
  select w.date
  from weighing w
  join entry e on e.id = w.entry_id
  where w.farm_id = sqlc.arg(farm_id)::uuid
    and w.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
    and w.deleted_at is null and e.deleted_at is null
) r
order by r.d desc
limit 1;

-- name: CyclesSeriesOpenAt :one
-- Whether the series has an open cycle at the farm other than except (§7.9, Q11: the "already has an open cycle"
-- check, kept literally).
select exists (
  select 1
  from cycle c
  where c.series_id = sqlc.arg(series_id)::uuid
    and c.farm_id = sqlc.arg(farm_id)::uuid
    and c.end_date is null
    and c.id <> sqlc.arg(except_id)::uuid
)::boolean as open_at;

-- name: CyclesCloseManual :exec
-- Closes the open cycle on the day before the new start (§6.4 C4): end_date and ended_by manual.
update cycle
set end_date = sqlc.arg(end_date)::date, ended_by = 'manual'
where id = sqlc.arg(cycle_id)::uuid
  and end_date is null;

-- name: CyclesInsertManual :one
-- Opens a manual cycle (§6.4 C4): started_by manual with its Motiv (start_reason), the guide the caller chose
-- (null: none), the caller as created_by and the clock's instant as created_at.
insert into cycle (series_id, farm_id, guide_id, start_date, started_by, start_reason, created_by, created_at)
values (sqlc.arg(series_id)::uuid, sqlc.arg(farm_id)::uuid, sqlc.narg(guide_id)::uuid, sqlc.arg(start_date)::date,
        'manual', sqlc.arg(start_reason)::text, sqlc.arg(created_by)::uuid, sqlc.arg(created_at)::timestamptz)
returning id;
