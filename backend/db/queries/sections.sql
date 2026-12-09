-- name: SectionsGet :one
-- One section (§7.3 section page, plan M6-D10, Q12) with its farm, its hall (the parent; null for a hall or a section
-- without parent), whether it is a hall (it has compartments) and whether it is retired (a retired section is still
-- served). No row for an unknown id.
select s.id, s.farm_id, s.code, s.parent_id, p.code as parent_code,
       (s.retired_at is not null)::boolean as retired,
       exists (select 1 from section c where c.parent_id = s.id)::boolean as is_hall
from section s
left join section p on p.id = s.parent_id
where s.id = sqlc.arg(section_id)::uuid;

-- name: SectionsCompartments :many
-- The compartments of a hall, retired ones included (the hall's figures sum them), in tree order.
select c.id, c.code
from section c
where c.parent_id = sqlc.arg(hall_id)::uuid
order by c.sort_order, c.code;

-- name: SectionsScopeBase :one
-- The base of §5.5 at a scope over [from_day, to_day] (plan M6-D10): placements plus transfers in from outside the
-- scope. The scope is the farm's bird-holding sections (a section without children; retired ones included) when
-- section_id is null, else those of the section: a hall's compartments, or the section itself. A transfer's peer is
-- inside the scope when it is a section of the farm and, for a section scope, that section or one of its
-- compartments. A transfer row without a peer section (migration rows may have none) is inside only at farm scope,
-- when the source farm of its transfer entry is this farm, as CalcFarmBase (and outside any hall, as the leaf query's
-- hall scope). At farm scope this is CalcFarmBase (TestScopeReadersMatchFarm checks they agree).
with leaf as (
  select l.id
  from section l
  where l.farm_id = sqlc.arg(farm_id)::uuid
    and not exists (select 1 from section c where c.parent_id = l.id)
    and (sqlc.narg(section_id)::uuid is null
         or l.id = sqlc.narg(section_id)::uuid or l.parent_id = sqlc.narg(section_id)::uuid)
)
-- The opening balance (M7-D11): the birds of the scope's leaves alive at the end of the day before from_day.
select (coalesce(sum(e.qty) filter (where e.sex = 'F'), 0)
        + (select coalesce(sum(ob.qty) filter (where ob.sex = 'F'), 0)
           from bird_event ob
           join leaf ol on ol.id = ob.section_id
           join entry oe on oe.id = ob.entry_id
           where ob.farm_id = sqlc.arg(farm_id)::uuid
             and ob.deleted_at is null
             and oe.deleted_at is null
             and ob.date < sqlc.arg(from_day)::date))::integer as base_f,
       (coalesce(sum(e.qty) filter (where e.sex = 'M'), 0)
        + (select coalesce(sum(ob.qty) filter (where ob.sex = 'M'), 0)
           from bird_event ob
           join leaf ol on ol.id = ob.section_id
           join entry oe on oe.id = ob.entry_id
           where ob.farm_id = sqlc.arg(farm_id)::uuid
             and ob.deleted_at is null
             and oe.deleted_at is null
             and ob.date < sqlc.arg(from_day)::date))::integer as base_m
from v_bird_event e
join leaf on leaf.id = e.section_id
join entry n on n.id = e.entry_id
left join section ps on ps.id = e.peer_section_id
where e.farm_id = sqlc.arg(farm_id)::uuid
  and e.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
  and (e.type = 'placement'
       or (e.type = 'transfer' and e.qty > 0
           and not (case when ps.id is not null
                         then ps.farm_id = sqlc.arg(farm_id)::uuid
                              and (sqlc.narg(section_id)::uuid is null
                                   or ps.id = sqlc.narg(section_id)::uuid or ps.parent_id = sqlc.narg(section_id)::uuid)
                         else sqlc.narg(section_id)::uuid is null
                              and coalesce(case when n.kind = 'transfer' then n.farm_id end, e.farm_id)
                                  = sqlc.arg(farm_id)::uuid
                    end)));

-- name: SectionsScopeRemovals :one
-- A scope's mortality, culls and sales over [from_day, to_day] (§5.4; the scope as SectionsScopeBase). Sales are
-- never deaths (D155). At farm scope this is CalcFarmRemovals.
with leaf as (
  select l.id
  from section l
  where l.farm_id = sqlc.arg(farm_id)::uuid
    and not exists (select 1 from section c where c.parent_id = l.id)
    and (sqlc.narg(section_id)::uuid is null
         or l.id = sqlc.narg(section_id)::uuid or l.parent_id = sqlc.narg(section_id)::uuid)
)
select coalesce(sum(x.deaths) filter (where x.sex = 'F'), 0)::integer as deaths_f,
       coalesce(sum(x.deaths) filter (where x.sex = 'M'), 0)::integer as deaths_m,
       coalesce(sum(x.culls) filter (where x.sex = 'F'), 0)::integer  as culls_f,
       coalesce(sum(x.culls) filter (where x.sex = 'M'), 0)::integer  as culls_m,
       coalesce(sum(x.sold) filter (where x.sex = 'F'), 0)::integer   as sold_f,
       coalesce(sum(x.sold) filter (where x.sex = 'M'), 0)::integer   as sold_m
from v_section_sex_delta x
join leaf on leaf.id = x.section_id
where x.farm_id = sqlc.arg(farm_id)::uuid
  and x.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date;

-- name: SectionsScopeLatestWeighings :many
-- CalcLatestWeighings over a scope (the scope as SectionsScopeBase): the latest live weighing per section × sex in
-- [from_day, to_day], with the birds of the section × sex at the end of the weighing day, ordered by sex, then newest
-- first, then the farm's tree (hall, then compartment).
with leaf as (
  select l.id
  from section l
  where l.farm_id = sqlc.arg(farm_id)::uuid
    and not exists (select 1 from section c where c.parent_id = l.id)
    and (sqlc.narg(section_id)::uuid is null
         or l.id = sqlc.narg(section_id)::uuid or l.parent_id = sqlc.narg(section_id)::uuid)
)
select w.section_id, s.code, w.sex, w.date, w.avg_weight_g,
       coalesce((select sum(x.delta)
                 from v_section_sex_delta x
                 where x.farm_id = w.farm_id
                   and x.section_id = w.section_id
                   and x.sex = w.sex
                   and x.date <= w.date), 0)::integer as alive_end
from (
  select distinct on (w.section_id, w.sex) w.farm_id, w.section_id, w.sex, w.date, w.avg_weight_g
  from weighing w
  join leaf on leaf.id = w.section_id
  join entry n on n.id = w.entry_id and n.deleted_at is null
  where w.farm_id = sqlc.arg(farm_id)::uuid
    and w.deleted_at is null
    and w.date between sqlc.arg(from_day)::date and sqlc.arg(to_day)::date
  order by w.section_id, w.sex, w.date desc
) w
join section s on s.id = w.section_id
left join section p on p.id = s.parent_id
order by w.sex, w.date desc, coalesce(p.sort_order, s.sort_order), coalesce(p.code, s.code), s.sort_order, s.code;
