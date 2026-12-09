-- name: SaleFarmContext :one
-- The farm context of a Vânzare save (§6.6, M7-D6), read under the farm lock: the farm's name and type (the hint and
-- the SAPT words), and the closed series whose cycle holds the day (closed_series_on, 0003; '' when none; closed →
-- 409 SERIES_CLOSED, §3.1). No row = no such farm.
select f.name as farm_name,
       f.type as farm_type,
       coalesce(closed_series_on(f.id, sqlc.arg(day)::date), '')::text as closed_series
from farm f
where f.id = sqlc.arg(farm_id)::uuid;

-- name: SaleSections :many
-- The sections of a farm with their codes, the leaf flag (no children: a hall holds no birds, §4.4) and the retired
-- flag, for the level-1 check of a sale (§7.0b: "a leaf of this farm, not retired"). One row with a null section when
-- the farm has none; no row when the farm doesn't exist.
select f.id as farm_id,
       s.id as section_id,
       s.code,
       not exists (select 1 from section c where c.parent_id = s.id) as is_leaf,
       coalesce(s.retired_at is not null, false)::boolean as retired
from farm f
left join section s on s.farm_id = f.id
where f.id = sqlc.arg(farm_id)::uuid
order by s.code;

-- name: SaleInsertBirdEvents :exec
-- The sale rows of one Vânzare save (§4.7, §6.6) in one statement: rows is a JSON array of {section_id, sex, qty}
-- with qty the negative delta (a sale takes birds out, bird_event_sign_ck). Only the sexes with a count are sent.
insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty)
select sqlc.arg(entry_id)::uuid, sqlc.arg(farm_id)::uuid, r.section_id, sqlc.arg(date)::date, r.sex, 'sale', r.qty
from jsonb_to_recordset(sqlc.arg(rows)::jsonb)
     as r(section_id uuid, sex sex, qty integer);

-- name: SaleUpdateBuyerNote :exec
-- The buyer and the note of a Vânzare (§6.6, M7-D8): a PUT writes the values it sends, an undo of its update the
-- values it restores. Only a sale's entry row is written (entry_buyer_ck, 0001).
update entry
set buyer = sqlc.narg(buyer)::text,
    note  = sqlc.narg(note)::text
where id = sqlc.arg(id)::uuid
  and kind = 'sale';
