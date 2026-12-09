-- name: TransferSections :many
-- The sections a Transfer names (M7-D5): the farm of each with its name, the code, whether it is a compartment
-- (is_leaf: no child section, a hall has children) and whether it is retired. An id that is not a section gives no
-- row (level 1 answers bad_type on it).
select s.id, s.farm_id, f.name as farm_name, s.code,
       not exists (select 1 from section c where c.parent_id = s.id) as is_leaf,
       (s.retired_at is not null)::boolean as retired
from section s
join farm f on f.id = s.farm_id
where s.id = any(sqlc.arg(ids)::uuid[]);

-- name: TransferClosedSeries :one
-- The closed series whose cycle holds day at a farm (empty when none, §3.1; closed_series_on, 0003), read under the
-- farm lock so a concurrent close is seen.
select coalesce(closed_series_on(sqlc.arg(farm_id)::uuid, sqlc.arg(day)::date), '')::text as closed_series;

-- name: TransferInsertBirdEvents :exec
-- The bird rows of one Transfer in one statement (§4.8, M7-D5): rows is a JSON array of {farm_id, section_id, sex,
-- qty, peer_section_id}, qty the signed delta (− out of the Din section, + into the În section), each row's peer the
-- other side. Type transfer. No key is taken, so no unique violation is possible here.
insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty, peer_section_id)
select sqlc.arg(entry_id)::uuid, r.farm_id, r.section_id, sqlc.arg(date)::date, r.sex, 'transfer'::bird_event_type,
       r.qty, r.peer_section_id
from jsonb_to_recordset(sqlc.arg(rows)::jsonb)
     as r(farm_id uuid, section_id uuid, sex sex, qty integer, peer_section_id uuid);
