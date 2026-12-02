-- name: TablesFeedDeliveries :many
-- The Hrană tab's farm figures (§7.4, plan M6 T5, Q3): one row per feed type of the farm with a movement (a live
-- delivery, a live allocation or a stock adjustment, as CalcStockEnd counts them) on or before period_to, with
-- delivered_in_period (a live delivery in [period_from, period_to]: the type has a Livrări column), then that type's
-- live deliveries per day of [from_day, to_day] (the loaded days): Σ kg, Σ total_lei of the priced ones (0 when
-- none is), and the count and Σ kg of the unpriced ones. A type without a delivery on the loaded days has one row
-- with a null date. Ordered by type name_key, id, then date.
with moved as (
  select fd.feed_type_id
  from feed_delivery fd
  join entry n on n.id = fd.entry_id and n.deleted_at is null
  where fd.farm_id = sqlc.arg(farm_id)::uuid
    and fd.deleted_at is null
    and fd.date <= sqlc.arg(period_to)::date
  union
  select fa.feed_type_id
  from feed_allocation fa
  join entry n on n.id = fa.entry_id and n.deleted_at is null
  where fa.farm_id = sqlc.arg(farm_id)::uuid
    and fa.deleted_at is null
    and fa.date <= sqlc.arg(period_to)::date
  union
  select sa.feed_type_id
  from feed_stock_adjustment sa
  where sa.farm_id = sqlc.arg(farm_id)::uuid
    and sa.date <= sqlc.arg(period_to)::date
), delivery as (
  select fd.feed_type_id, fd.date, fd.qty_kg, fd.total_lei
  from feed_delivery fd
  join entry n on n.id = fd.entry_id and n.deleted_at is null
  where fd.farm_id = sqlc.arg(farm_id)::uuid
    and fd.deleted_at is null
    and fd.date between least(sqlc.arg(period_from)::date, sqlc.arg(from_day)::date)
                    and greatest(sqlc.arg(period_to)::date, sqlc.arg(to_day)::date)
), day as (
  select d.feed_type_id, d.date, sum(d.qty_kg) as kg, coalesce(sum(d.total_lei), 0) as lei,
         count(*) filter (where d.total_lei is null) as unpriced,
         coalesce(sum(d.qty_kg) filter (where d.total_lei is null), 0) as unpriced_kg
  from delivery d
  where d.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
  group by d.feed_type_id, d.date
)
select ft.id as feed_type_id, ft.name, ft.for_sex,
       exists (select 1 from delivery d
               where d.feed_type_id = ft.id
                 and d.date between sqlc.arg(period_from)::date and sqlc.arg(period_to)::date)::boolean
         as delivered_in_period,
       dy.date,
       coalesce(dy.kg, 0)::numeric as kg,
       coalesce(dy.lei, 0)::numeric as lei,
       coalesce(dy.unpriced, 0)::integer as unpriced,
       coalesce(dy.unpriced_kg, 0)::numeric as unpriced_kg
from moved m
join feed_type ft on ft.id = m.feed_type_id
left join day dy on dy.feed_type_id = ft.id
order by ft.name_key, ft.id, dy.date;
