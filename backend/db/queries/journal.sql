-- name: JournalPage :many
-- The Jurnal of a farm (§7.5, plan M6-D9, Q10): one row per live entry with a live child row on the farm (a transfer
-- shows on both farms, each with its own side), never a `migration` entry, plus the farm's cycle marks (start on
-- start_date, end on end_date; not under a section filter, shown whatever the types). Keyset order: date desc, then
-- k desc, then id desc, where k is the entry's created_at, a fixed low instant for a start mark (the oldest row of its
-- day) and a fixed high one for an end mark (the newest). Filters: rows dated in [lo, hi] (lo null = no bound),
-- strictly before the cursor (c_date, c_k, c_id) when given, the types (§7.4 chips; `hrana` matches feed rows and
-- deliveries; null = every type) and the section (rows with a child on it or, for a hall, on its compartments).
-- The child rows of each page row are aggregated here: signed Σ qty per sex and the section codes per bird row
-- type, the egg units and eggs, the feed rows with their kg (kg_recorded, else g × birds at the start of the day,
-- the consumption rule, read from the live bird rows with no dense view, ARC-6) and the save's "{n} din {m}" count,
-- the delivery kg and type (never a price), the weighing means. Codes come in tree order (hall, then compartment).
-- `corrected` is the entry's latest correction as the entry read names it (EntryReadHead, M5 COR-1): an update audit
-- row not by the author in the creation-day window and not undone, with its user and instant, null when none. That
-- is the only audit_log read: no audit row or price is ever returned (plan M6-D9). No row = nothing to show.
with sec as (
  select s.id
  from section s
  where s.farm_id = sqlc.arg(farm_id)::uuid
    and (s.id = sqlc.narg(section_id)::uuid or s.parent_id = sqlc.narg(section_id)::uuid)
), ent as (
  select e.id, e.date, e.created_at as k, null::text as mark
  from entry e
  where e.deleted_at is null
    and e.kind <> 'migration'
    and (e.farm_id = sqlc.arg(farm_id)::uuid or e.peer_farm_id = sqlc.arg(farm_id)::uuid)
    and e.date <= sqlc.arg(hi)::date
    and (sqlc.narg(lo)::date is null or e.date >= sqlc.narg(lo)::date)
    and (sqlc.narg(c_date)::date is null
         or (e.date, e.created_at, e.id) < (sqlc.narg(c_date)::date, sqlc.narg(c_k)::timestamptz, sqlc.narg(c_id)::uuid))
    and exists (
      select 1
      from (
        select b.section_id,
               (case b.type when 'mortality' then 'mortalitate' when 'cull' then 'sacrificare'
                            when 'sexing_error' then 'eroare_sexare' when 'transfer' then 'transfer'
                            when 'placement' then 'populare' when 'sale' then 'vanzare' end)::text as chip
        from bird_event b
        where b.entry_id = e.id and b.farm_id = sqlc.arg(farm_id)::uuid and b.deleted_at is null
        union all
        select g.section_id, 'oua' from egg_production g
        where g.entry_id = e.id and g.farm_id = sqlc.arg(farm_id)::uuid and g.deleted_at is null
        union all
        select fa.section_id, 'hrana' from feed_allocation fa
        where fa.entry_id = e.id and fa.farm_id = sqlc.arg(farm_id)::uuid and fa.deleted_at is null
        union all
        select null::uuid, 'hrana' from feed_delivery fd
        where fd.entry_id = e.id and fd.farm_id = sqlc.arg(farm_id)::uuid and fd.deleted_at is null
        union all
        select w.section_id, 'cantarire' from weighing w
        where w.entry_id = e.id and w.farm_id = sqlc.arg(farm_id)::uuid and w.deleted_at is null
      ) ch
      where (sqlc.narg(types)::text[] is null or ch.chip = any(sqlc.narg(types)::text[]))
        and (sqlc.narg(section_id)::uuid is null or ch.section_id in (select sec.id from sec))
    )
  order by e.date desc, e.created_at desc, e.id desc
  limit sqlc.arg(lim)::integer
), marks as (
  select c.id, c.start_date as date, '1970-01-01 00:00:00+00'::timestamptz as k, 'start'::text as mark
  from cycle c
  where c.farm_id = sqlc.arg(farm_id)::uuid
  union all
  select c.id, c.end_date as date, '9999-12-31 00:00:00+00'::timestamptz as k, 'end'::text as mark
  from cycle c
  where c.farm_id = sqlc.arg(farm_id)::uuid and c.end_date is not null
), mk as (
  select m.id, m.date, m.k, m.mark
  from marks m
  where sqlc.narg(section_id)::uuid is null
    and m.date <= sqlc.arg(hi)::date
    and (sqlc.narg(lo)::date is null or m.date >= sqlc.narg(lo)::date)
    and (sqlc.narg(c_date)::date is null
         or (m.date, m.k, m.id) < (sqlc.narg(c_date)::date, sqlc.narg(c_k)::timestamptz, sqlc.narg(c_id)::uuid))
  order by m.date desc, m.k desc, m.id desc
  limit sqlc.arg(lim)::integer
), p as (
  select u.id, u.date, u.k, u.mark
  from (select ent.id, ent.date, ent.k, ent.mark from ent union all select mk.id, mk.date, mk.k, mk.mark from mk) u
  order by u.date desc, u.k desc, u.id desc
  limit sqlc.arg(lim)::integer
)
select p.id, p.date::date as date, p.k::timestamptz as k, p.mark,
       e.kind as entry_kind, e.source as entry_source, e.created_by, e.created_at,
       e.farm_id as entry_farm_id, e.peer_farm_id,
       au.name as author,
       ff.name as from_farm, pf.name as to_farm,
       coalesce(e.corrected, false)::boolean as corrected,
       cu.name as corrected_by, ca.at as corrected_at,
       (e.id is not null
        and coalesce(closed_series_on(e.farm_id, e.date), closed_series_on(e.peer_farm_id, e.date)) is not null)::boolean
         as series_closed,
       ms.name as mark_series,
       cs.placement_date, cs.age_at_placement_days,
       coalesce(bd.bird_f, 0)::integer as bird_f, coalesce(bd.bird_m, 0)::integer as bird_m,
       coalesce(bd.has_f, false)::boolean as has_f, coalesce(bd.has_m, false)::boolean as has_m,
       coalesce(bd.bird_codes, '{}')::text[] as bird_codes,
       coalesce(bd.mort_codes, '{}')::text[] as mort_codes,
       coalesce(bd.cull_codes, '{}')::text[] as cull_codes,
       coalesce(bd.sexing_codes, '{}')::text[] as sexing_codes,
       coalesce(bd.out_codes, '{}')::text[] as out_codes,
       coalesce(bd.in_codes, '{}')::text[] as in_codes,
       coalesce(eg.egg_codes, '{}')::text[] as egg_codes,
       coalesce(eg.eggs, 0)::integer as eggs,
       coalesce(fd.feed_rows, 0)::integer as feed_rows,
       coalesce(fd.feed_kg, 0)::numeric as feed_kg,
       coalesce(fd.feed_codes, '{}')::text[] as feed_codes,
       coalesce(fo.feed_of, 0)::integer as feed_of,
       coalesce(dl.deliveries, 0)::integer as deliveries,
       coalesce(dl.delivery_kg, 0)::numeric as delivery_kg,
       coalesce(dl.delivery_type, '')::text as delivery_type,
       coalesce(wg.n_f, 0)::integer as weight_n_f, coalesce(wg.weight_f, 0)::numeric as weight_f,
       coalesce(wg.n_m, 0)::integer as weight_n_m, coalesce(wg.weight_m, 0)::numeric as weight_m,
       coalesce(wg.weight_codes, '{}')::text[] as weight_codes
from p
left join entry e on p.mark is null and e.id = p.id
left join app_user au on au.id = e.created_by
left join lateral (
  -- The entry's latest correction (M5 COR-1, as EntryReadHead): an update not by the author in the creation-day
  -- window, and not undone (an undo always follows the update it undoes directly, M5 Q8).
  select x.id
  from (
    select a.id, a.at, a.action, a.same_day_author,
           lead(a.action) over (order by a.at, a.id) as next_action
    from audit_log a
    where a.entry_id = e.id
  ) x
  where e.corrected and x.action = 'update' and not x.same_day_author and x.next_action is distinct from 'undo'
  order by x.at desc, x.id desc
  limit 1
) lc on true
left join audit_log ca on ca.id = lc.id
left join app_user cu on cu.id = ca.user_id
left join farm ff on ff.id = e.farm_id
left join farm pf on pf.id = e.peer_farm_id
left join cycle mc on p.mark is not null and mc.id = p.id
left join series ms on ms.id = mc.series_id
-- SAPT: the series of the farm's cycle holding the row's day (a mark's own cycle); a farm's cycles never overlap.
left join cycle cy on cy.farm_id = sqlc.arg(farm_id)::uuid
     and cy.start_date <= p.date
     and (cy.end_date is null or cy.end_date >= p.date)
left join series cs on cs.id = cy.series_id
left join lateral (
  select sum(x.f)::integer as bird_f, sum(x.m)::integer as bird_m, bool_or(x.has_f) as has_f, bool_or(x.has_m) as has_m,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) as bird_codes,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) filter (where x.mort) as mort_codes,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) filter (where x.cull) as cull_codes,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) filter (where x.sexing) as sexing_codes,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) filter (where x.tout) as out_codes,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) filter (where x.tin) as in_codes
  from (
    select s.code, coalesce(h.sort_order, s.sort_order) as o1, coalesce(h.code, s.code) as o2, (h.id is not null) as o3,
           s.sort_order as o4,
           coalesce(sum(b.qty) filter (where b.sex = 'F'), 0) as f, coalesce(sum(b.qty) filter (where b.sex = 'M'), 0) as m,
           bool_or(b.sex = 'F') as has_f, bool_or(b.sex = 'M') as has_m,
           bool_or(b.type = 'mortality') as mort, bool_or(b.type = 'cull') as cull,
           bool_or(b.type = 'sexing_error') as sexing,
           bool_or(b.type = 'transfer' and b.qty < 0) as tout, bool_or(b.type = 'transfer' and b.qty > 0) as tin
    from bird_event b
    join section s on s.id = b.section_id
    left join section h on h.id = s.parent_id
    where b.entry_id = e.id and b.farm_id = sqlc.arg(farm_id)::uuid and b.deleted_at is null
    group by s.id, s.code, s.sort_order, h.id, h.code, h.sort_order
  ) x
) bd on true
left join lateral (
  select array_agg(x.code order by x.sort_order, x.code) as egg_codes, sum(x.eggs) as eggs
  from (
    select s.code, s.sort_order,
           coalesce(g.cat1, 0) + coalesce(g.cat2, 0) + coalesce(g.cat3, 0) + coalesce(g.hatching_eggs, 0) as eggs
    from egg_production g
    join section s on s.id = g.section_id
    where g.entry_id = e.id and g.farm_id = sqlc.arg(farm_id)::uuid and g.deleted_at is null
  ) x
) eg on true
left join lateral (
  select sum(x.n) as feed_rows, sum(x.kg) as feed_kg,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) as feed_codes
  from (
    select s.code, coalesce(h.sort_order, s.sort_order) as o1, coalesce(h.code, s.code) as o2, (h.id is not null) as o3,
           s.sort_order as o4, count(*) as n,
           sum(coalesce(fa.kg_recorded, fa.g_per_bird * coalesce(al.alive, 0) / 1000.0)) as kg
    from feed_allocation fa
    join section s on s.id = fa.section_id
    left join section h on h.id = s.parent_id
    left join lateral (
      select sum(b.qty) as alive
      from bird_event b
      join entry n on n.id = b.entry_id and n.deleted_at is null
      where b.section_id = fa.section_id and b.sex = fa.sex and b.date < fa.date and b.deleted_at is null
    ) al on true
    where fa.entry_id = e.id and fa.farm_id = sqlc.arg(farm_id)::uuid and fa.deleted_at is null
    group by s.id, s.code, s.sort_order, h.id, h.code, h.sort_order
  ) x
) fd on true
left join lateral (
  -- The section × sex rows of a Hrană zilnică save's day: a section that holds birds, not retired, with birds at
  -- the start of the day (entries.isFeedRow).
  select count(*) as feed_of
  from (
    select b.section_id, b.sex
    from bird_event b
    join entry n on n.id = b.entry_id and n.deleted_at is null
    join section s on s.id = b.section_id
    where e.kind = 'feed_daily'
      and b.farm_id = sqlc.arg(farm_id)::uuid
      and b.date < p.date
      and b.deleted_at is null
      and s.retired_at is null
      and not exists (select 1 from section c where c.parent_id = s.id)
    group by b.section_id, b.sex
    having sum(b.qty) > 0
  ) y
) fo on true
left join lateral (
  select count(*) as deliveries, sum(d.qty_kg) as delivery_kg, min(t.name) as delivery_type
  from feed_delivery d
  join feed_type t on t.id = d.feed_type_id
  where d.entry_id = e.id and d.farm_id = sqlc.arg(farm_id)::uuid and d.deleted_at is null
) dl on true
left join lateral (
  -- A weighing's figure per sex: the mean of its sections' averages (one section in every app save).
  select sum(x.n_f) as n_f, sum(x.sum_f) / nullif(sum(x.n_f), 0) as weight_f,
         sum(x.n_m) as n_m, sum(x.sum_m) / nullif(sum(x.n_m), 0) as weight_m,
         array_agg(x.code order by x.o1, x.o2, x.o3, x.o4, x.code) as weight_codes
  from (
    select s.code, coalesce(h.sort_order, s.sort_order) as o1, coalesce(h.code, s.code) as o2, (h.id is not null) as o3,
           s.sort_order as o4,
           sum(w.avg_weight_g) filter (where w.sex = 'F') as sum_f, count(*) filter (where w.sex = 'F') as n_f,
           sum(w.avg_weight_g) filter (where w.sex = 'M') as sum_m, count(*) filter (where w.sex = 'M') as n_m
    from weighing w
    join section s on s.id = w.section_id
    left join section h on h.id = s.parent_id
    where w.entry_id = e.id and w.farm_id = sqlc.arg(farm_id)::uuid and w.deleted_at is null
    group by s.id, s.code, s.sort_order, h.id, h.code, h.sort_order
  ) x
) wg on true
order by p.date desc, p.k desc, p.id desc;

-- name: JournalSectionOnFarm :one
-- Whether a section (retired or not) belongs to the farm: the Jurnal's sectionId check (§7.5, Q10; 404 otherwise).
select exists (
  select 1 from section s where s.id = sqlc.arg(section_id)::uuid and s.farm_id = sqlc.arg(farm_id)::uuid
)::boolean as on_farm;
