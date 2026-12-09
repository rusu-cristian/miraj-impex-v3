-- Introdus azi (SPEC §7.8, M9-D6, T12). Owned by entries/today*.go. Counts are derived, never read from here: the
-- alive figures, the lay % and the stock come from the calc readers on the same snapshot.

-- name: TodayEntries :many
-- The caller's live entries created in [day_start, day_end) (the local day's instants, never the clock inside SQL),
-- newest first, with the farm's name (and the peer farm's, for a transfer between farms) and the closed series of the
-- entry's date (as EntryChangeLock: a closed series is read-only for everyone, §3.1). Served by entry_author_day_idx.
-- updated_at is null for an entry never changed after its creation.
select e.id, e.kind, e.date, e.farm_id, e.peer_farm_id, f.name as farm_name, pf.name as peer_farm_name,
       e.created_by, e.created_at, e.updated_at,
       coalesce(closed_series_on(e.farm_id, e.date), closed_series_on(e.peer_farm_id, e.date), '')::text as closed_series
from entry e
join farm f on f.id = e.farm_id
left join farm pf on pf.id = e.peer_farm_id
where e.created_by = sqlc.arg(author)::uuid
  and e.deleted_at is null
  and e.created_at >= sqlc.arg(day_start)::timestamptz
  and e.created_at < sqlc.arg(day_end)::timestamptz
order by e.created_at desc, e.id desc;

-- name: TodayBirdRows :many
-- The live bird_event rows of the given entries with their section (code, hall code) in tree order, ♀ before ♂, then
-- by type. qty is the signed stored delta.
select b.entry_id, b.farm_id, b.section_id, s.code, coalesce(p.code, s.code)::text as hall_code,
       b.sex, b.type, b.qty
from bird_event b
join section s on s.id = b.section_id
left join section p on p.id = s.parent_id
where b.entry_id = any(sqlc.arg(entry_ids)::uuid[])
  and b.deleted_at is null
order by b.entry_id, coalesce(p.sort_order, s.sort_order), coalesce(p.code, s.code), s.sort_order, s.code, b.sex, b.type;

-- name: TodayEggRows :many
-- The live egg_production rows of the given entries (one per egg unit) with the unit's code, in tree order. total_eggs
-- is null until all four values are filled (D53).
select g.entry_id, g.section_id, s.code, g.hatching_eggs, g.total_eggs
from egg_production g
join section s on s.id = g.section_id
where g.entry_id = any(sqlc.arg(entry_ids)::uuid[])
  and g.deleted_at is null
order by g.entry_id, s.sort_order, s.code;

-- name: TodayFeedRows :many
-- The live feed_allocation rows of the given entries with their section code and feed type name, in tree order,
-- ♀ before ♂. kg_recorded is set only on imported rows (D163).
select fa.entry_id, fa.section_id, s.code, fa.sex, ft.name as feed_type_name, fa.g_per_bird, fa.kg_recorded
from feed_allocation fa
join section s on s.id = fa.section_id
left join section p on p.id = s.parent_id
join feed_type ft on ft.id = fa.feed_type_id
where fa.entry_id = any(sqlc.arg(entry_ids)::uuid[])
  and fa.deleted_at is null
order by fa.entry_id, coalesce(p.sort_order, s.sort_order), coalesce(p.code, s.code), s.sort_order, s.code, fa.sex;

-- name: TodayDeliveryRows :many
-- The live feed_delivery rows of the given entries with the feed type: kg and type, never a price (Introdus azi
-- carries no lei for any role).
select d.entry_id, d.feed_type_id, ft.name as feed_type_name, d.qty_kg
from feed_delivery d
join feed_type ft on ft.id = d.feed_type_id
where d.entry_id = any(sqlc.arg(entry_ids)::uuid[])
  and d.deleted_at is null
order by d.entry_id, ft.name_key, d.id;

-- name: TodayWeighingRows :many
-- The live weighing rows of the given entries with their section code, in tree order, ♀ before ♂.
select w.entry_id, w.section_id, s.code, w.sex, w.avg_weight_g
from weighing w
join section s on s.id = w.section_id
left join section p on p.id = s.parent_id
where w.entry_id = any(sqlc.arg(entry_ids)::uuid[])
  and w.deleted_at is null
order by w.entry_id, coalesce(p.sort_order, s.sort_order), coalesce(p.code, s.code), s.sort_order, s.code, w.sex;

-- name: TodayFarmCount :one
-- How many farms the caller has (the group title carries the farm's name when more than one, D99): every farm for
-- the owner (all_farms), else the listed ones.
select count(*)::integer
from farm f
where sqlc.arg(all_farms)::boolean or f.id = any(sqlc.arg(farm_ids)::uuid[]);
