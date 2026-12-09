-- Alerts of one farm (SPEC §5.11, §5.12, M8-D6, M8-D8). Package internal/alerts.

-- name: AlertsSectionWindow :many
-- Per bird-holding section (a section without children) × sex × day of [from_day, to_day] (§5.3, §5.7, §5.11):
-- birds at the start and end of the day, whether a live mortality row was entered, and the day's live allocation:
-- fed or not and the typed g (null for a migrated kg-only row). One row per section × sex × day, even a day
-- without events (the grid is dense), newest day first, then in tree order (hall, then compartment), ♀ before ♂.
-- Equal, day by day, to CalcSectionFeedDay (the equivalence test). Reads the sparse delta view only: no dense view
-- and no database "today" (ARC-6). The running sum has one row per day in each partition, so the `rows` frame is exact.
with leaf as (
  select s.id, s.code, coalesce(p.id, s.id) as hall_id, coalesce(p.code, s.code) as hall_code,
         coalesce(p.sort_order, s.sort_order) as hall_sort, s.sort_order
  from section s
  left join section p on p.id = s.parent_id
  where s.farm_id = sqlc.arg(farm_id)::uuid
    and not exists (select 1 from section c where c.parent_id = s.id)
), sx as (
  select unnest(array['F', 'M']::sex[]) as sex
), days as (
  select g::date as day
  from generate_series(sqlc.arg(from_day)::date, sqlc.arg(to_day)::date, interval '1 day') g
), base as (
  select x.section_id, x.sex, sum(x.delta)::integer as alive
  from v_section_sex_delta x
  where x.farm_id = sqlc.arg(farm_id)::uuid
    and x.date < sqlc.arg(from_day)::date
  group by 1, 2
), win as (
  select x.section_id, x.sex, x.date, sum(x.delta)::integer as delta, bool_or(x.mortality_entered) as mortality_entered
  from v_section_sex_delta x
  where x.farm_id = sqlc.arg(farm_id)::uuid
    and x.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
  group by 1, 2, 3
), grid as (
  select l.*, sx.sex, d.day, coalesce(b.alive, 0) as base_alive, coalesce(w.delta, 0) as delta,
         coalesce(w.mortality_entered, false) as mortality_entered
  from leaf l
  cross join sx
  cross join days d
  left join base b on b.section_id = l.id and b.sex = sx.sex
  left join win w on w.section_id = l.id and w.sex = sx.sex and w.date = d.day
)
select g.id as section_id, g.code, g.hall_id::uuid as hall_id, g.hall_code::text as hall_code, g.sex::sex as sex, g.day::date as day,
       (g.base_alive + coalesce(sum(g.delta) over (partition by g.id, g.sex order by g.day
                                                    rows between unbounded preceding and 1 preceding), 0))::integer as alive_start,
       (g.base_alive + sum(g.delta) over (partition by g.id, g.sex order by g.day
                                          rows between unbounded preceding and current row))::integer as alive_end,
       g.mortality_entered::boolean as mortality_entered,
       (fa.id is not null)::boolean as fed,
       fa.g_per_bird as g
from grid g
left join lateral (
  select fa.id, fa.g_per_bird
  from feed_allocation fa
  join entry n on n.id = fa.entry_id and n.deleted_at is null
  where fa.section_id = g.id and fa.sex = g.sex and fa.date = g.day and fa.deleted_at is null
) fa on true
order by g.day desc, g.hall_sort, g.hall_code, g.sort_order, g.code, g.sex;

-- name: AlertsUnpriced :many
-- The unpriced deliveries of the asked farms, per farm × feed type (M8-D8): the S12 list of PricesUnpriced (live
-- delivery and entry, no total, not inside a cycle of a closed series), counted and summed. Order: farm, type.
select fd.farm_id, f.name as farm_name, f.name_key as farm_name_key,
       ft.name as feed_type_name, ft.name_key as feed_type_name_key, ft.for_sex,
       count(*)::integer as count, sum(fd.qty_kg)::numeric as kg,
       min(fd.date)::date as first_date, max(fd.date)::date as last_date
from feed_delivery fd
join entry n on n.id = fd.entry_id and n.deleted_at is null
join farm f on f.id = fd.farm_id
join feed_type ft on ft.id = fd.feed_type_id
where fd.farm_id = any(sqlc.arg(farm_ids)::uuid[])
  and fd.deleted_at is null
  and fd.total_lei is null
  and closed_series_on(fd.farm_id, fd.date) is null
group by fd.farm_id, f.name, f.name_key, ft.id, ft.name, ft.name_key, ft.for_sex
order by f.name_key, ft.name_key;
