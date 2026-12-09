-- Guide change PATCH /api/cycles/{id}/guide (SPEC §6.4 C5, §7.9; M7 D10). Package internal/farms.

-- name: CycleGuideGet :one
-- The cycle a guide change names (M7 D10): its farm (id, name, type), its series (id, name, status, placement, age
-- at placement), its dates and its guide (name). Read once before the farm lock, to lock the right farm, and again
-- under it. No row = an unknown cycle (404).
select c.id, c.farm_id, f.name as farm_name, f.type as farm_type,
       c.series_id, s.name as series_name, s.status as series_status, s.placement_date, s.age_at_placement_days,
       c.start_date, c.end_date, c.guide_id, g.name as guide_name
from cycle c
join farm f on f.id = c.farm_id
join series s on s.id = c.series_id
left join guide g on g.id = c.guide_id
where c.id = sqlc.arg(id)::uuid;

-- name: CycleGuideGuide :one
-- The guide a change names (§6.4 C5): its name and type. No row = an unknown guide (400 on guideId).
select g.id, g.name, g.type
from guide g
where g.id = sqlc.arg(id)::uuid;

-- name: CycleGuideSet :execrows
-- Sets the cycle's guide (§6.4 C5, D10); null clears it. The Go check runs first; cycle_guide_type_trg (23514) is the
-- safety net.
update cycle
set guide_id = sqlc.narg(guide_id)::uuid
where id = sqlc.arg(id)::uuid;
