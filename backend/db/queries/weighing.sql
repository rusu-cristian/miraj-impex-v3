-- Cântărire (SPEC §6.9, §7.8, M9-D3, D5). Owned by entries/weighing.go, entries/weighingform.go and, from T9,
-- entries/kind_weighing.go and entries/weighing_update.go. The level-1 section codes come from SaleSections
-- (sale.sql); the weighing arms of the soft delete, restore and restore-holder statements are in entrydelete.sql.

-- name: WeighingFormSections :many
-- Every leaf section of a farm (a section without children, retired ones included and flagged) with its birds per
-- sex at the start (Σ deltas before the day) and at the end (Σ deltas up to and including the day) of the day, in
-- tree order (hall, then compartment). A running sum over v_section_sex_delta with the explicit day (no app_today(),
-- ARC-6). Used under the farm lock by the save (W1: no birds of that sex at the start or the end of the day) and by
-- the form state (the sections it lists). Counts are never stored (D01).
with leaf as (
  select s.id, s.code, s.sort_order, s.retired_at, coalesce(p.code, s.code) as hall_code,
         coalesce(p.sort_order, s.sort_order) as hall_sort
  from section s
  left join section p on p.id = s.parent_id
  where s.farm_id = sqlc.arg(farm_id)::uuid
    and not exists (select 1 from section c where c.parent_id = s.id)
), alive as (
  select x.section_id, x.sex,
         coalesce(sum(x.delta) filter (where x.date < sqlc.arg(day)::date), 0) as alive_start,
         sum(x.delta) as alive_end
  from v_section_sex_delta x
  where x.farm_id = sqlc.arg(farm_id)::uuid
    and x.date <= sqlc.arg(day)::date
  group by x.section_id, x.sex
)
select l.id as section_id, l.code, l.hall_code, (l.retired_at is not null)::boolean as retired,
       coalesce(sum(a.alive_start) filter (where a.sex = 'F'), 0)::integer as alive_start_f,
       coalesce(sum(a.alive_start) filter (where a.sex = 'M'), 0)::integer as alive_start_m,
       coalesce(sum(a.alive_end) filter (where a.sex = 'F'), 0)::integer as alive_end_f,
       coalesce(sum(a.alive_end) filter (where a.sex = 'M'), 0)::integer as alive_end_m
from leaf l
left join alive a on a.section_id = l.id
group by l.id, l.code, l.hall_code, l.retired_at, l.sort_order, l.hall_sort
order by l.hall_sort, l.hall_code, l.sort_order, l.code;

-- name: WeighingContext :one
-- The farm context of a Cântărire form or save on a day (§5.10, §6.9): the farm; the cycle whose [start_date,
-- end_date] contains the day (an open cycle has no end) with its series (name, age parameters) and its guide
-- snapshot id; the closed series whose cycle contains the day (closed_series_on, 0003; '' when none, §3.1); whether
-- the farm has an open cycle now; and the end of the farm's latest closed cycle (the "empty since" of an empty
-- farm). No row for an unknown farm.
select f.id as farm_id, f.name as farm_name,
       c.id as cycle_id, c.start_date as cycle_start, c.guide_id, s.name as series_name, s.placement_date,
       s.age_at_placement_days,
       coalesce(closed_series_on(f.id, sqlc.arg(day)::date), '')::text as closed_series,
       exists (select 1 from cycle o where o.farm_id = f.id and o.end_date is null)::boolean as open_cycle,
       (select o.end_date from cycle o where o.farm_id = f.id and o.end_date is not null
        order by o.end_date desc limit 1) as last_cycle_end
from farm f
left join cycle c on c.farm_id = f.id
                 and c.start_date <= sqlc.arg(day)::date
                 and (c.end_date is null or c.end_date >= sqlc.arg(day)::date)
left join series s on s.id = c.series_id
where f.id = sqlc.arg(farm_id)::uuid;

-- name: WeighingOnKey :one
-- The live weighing holding the (section, day, sex) key (the weighing_uq rule: a row not soft-deleted) with its
-- values and its entry: id, kind, author id and name, creation instant, source and version instant
-- (coalesce(updated_at, created_at), §12.5). An imported weighing has no author and source 'migration'. No row =
-- the key is free. Read under the farm lock for W5, on the pool to name the holder of a weighing_uq violation, and
-- by the form state (its `existing`).
select w.id as weighing_id, w.entry_id, w.avg_weight_g, w.cv_pct, w.uniformity_pct, w.sample_size,
       n.kind, n.created_by, n.created_at, n.source,
       coalesce(n.updated_at, n.created_at)::timestamptz as version_at,
       u.name as author
from weighing w
join entry n on n.id = w.entry_id
left join app_user u on u.id = n.created_by
where w.section_id = sqlc.arg(section_id)::uuid
  and w.date = sqlc.arg(date)::date
  and w.sex = sqlc.arg(sex)::sex
  and w.deleted_at is null;

-- name: WeighingPrevious :one
-- The latest live weighing of a section × sex before a day, within the cycle that starts on or before it (the form's
-- "Săpt. trecută" line, S8): its date and mean weight. No row = none yet in the cycle.
select w.date, w.avg_weight_g
from weighing w
where w.section_id = sqlc.arg(section_id)::uuid
  and w.sex = sqlc.arg(sex)::sex
  and w.deleted_at is null
  and w.date < sqlc.arg(day)::date
  and w.date >= sqlc.arg(cycle_start)::date
order by w.date desc
limit 1;

-- name: InsertWeighing :one
-- The one row of a Cântărire save (§4.8): cv, uniformity and sample are optional (D95). A key already live violates
-- weighing_uq (23505, mapped after the transaction to 409 ALREADY_ENTERED, M3 D2). Returns the row id.
insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g, cv_pct, uniformity_pct, sample_size)
values (sqlc.arg(entry_id), sqlc.arg(farm_id), sqlc.arg(section_id), sqlc.arg(date), sqlc.arg(sex),
        sqlc.arg(avg_weight_g), sqlc.narg(cv_pct), sqlc.narg(uniformity_pct), sqlc.narg(sample_size))
returning id;

-- name: EntryWeighingRows :many
-- The live weighing rows of one entry with their section's code and hall code (the entry's snapshot and `values`,
-- M9-D5), in section order.
select w.id, w.section_id, s.code as section_code, coalesce(p.code, s.code) as hall_code, w.date, w.sex,
       w.avg_weight_g, w.cv_pct, w.uniformity_pct, w.sample_size
from weighing w
join section s on s.id = w.section_id
left join section p on p.id = s.parent_id
where w.entry_id = sqlc.arg(entry_id)::uuid
  and w.deleted_at is null
order by s.code, w.sex, w.id;

-- name: EntryUpdateWeighingRow :execrows
-- Changes the live weighing row of one entry in place (M9-D5: the key stays, so does its weighing_uq entry): mean
-- weight, CV, uniformity and sample size; a null clears an optional value. Returns how many rows changed (the caller
-- checks it is 1).
update weighing
set avg_weight_g   = sqlc.arg(avg_weight_g),
    cv_pct         = sqlc.narg(cv_pct),
    uniformity_pct = sqlc.narg(uniformity_pct),
    sample_size    = sqlc.narg(sample_size)
where id = sqlc.arg(id)::uuid
  and entry_id = sqlc.arg(entry_id)::uuid
  and deleted_at is null;
