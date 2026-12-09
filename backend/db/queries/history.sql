-- Istoric modificări (SPEC §7.10, M9 T10): the read side of audit_log. Never selects old_values / new_values.
-- Scope (M9-D7, Q9): the owner (owner = true) sees every row; a manager only rows whose farm_ids overlap his farms
-- ($farms), minus the owner-only setup, series and user actions. Vets and viewers never reach these queries.
-- Listed rows (A10): every action except a plain create; a create is listed only when it carries a voice transcript.
-- Today is not read from the database: the window arrives as parameters (no app_today()).

-- name: HistoryRows :many
-- One page of listed audit rows, newest first, keyset on (at, id). from_at / to_at are the window's local-day
-- bounds as instants (to_at exclusive), both null for the whole history. entry_id, user_id, farm_id and types are
-- optional filters; cursor_at / cursor_id are the last row of the previous page. The row carries the series (placement
-- date, age at placement) of the cycle of its first farm on record_date, for the SAPT (null without a cycle, a
-- farm or a date). farm_names keeps the farm_ids order.
select a.id, a.at, a.user_id, u.name as user_name, u.role as user_role, a.action, a.entry_id, a.summary,
       a.record_date,
       s.placement_date, s.age_at_placement_days,
       coalesce((select array_agg(f.name order by o.ord)
                 from unnest(a.farm_ids) with ordinality as o(id, ord)
                 join farm f on f.id = o.id), '{}')::text[] as farm_names,
       a.changes, a.reason, a.same_day_author, a.source, a.voice_transcript
from audit_log a
left join app_user u on u.id = a.user_id
left join cycle c on c.farm_id = a.farm_ids[1]
                 and daterange(c.start_date, coalesce(c.end_date, 'infinity'::date), '[]') @> a.record_date
left join series s on s.id = c.series_id
where (a.action <> 'create' or a.voice_transcript is not null)
  and (sqlc.arg(owner)::bool
       or (a.farm_ids && sqlc.arg(farms)::uuid[]
           and a.action not in ('setup_change', 'series_create', 'series_age_change', 'series_close',
                                'user_change', 'password_reset', 'user_deactivate', 'user_reactivate')))
  and (sqlc.narg(from_at)::timestamptz is null or a.at >= sqlc.narg(from_at)::timestamptz)
  and (sqlc.narg(to_at)::timestamptz is null or a.at < sqlc.narg(to_at)::timestamptz)
  and (sqlc.narg(entry_id)::uuid is null or a.entry_id = sqlc.narg(entry_id)::uuid)
  and (sqlc.narg(user_id)::uuid is null or a.user_id = sqlc.narg(user_id)::uuid)
  and (sqlc.narg(farm_id)::uuid is null or a.farm_ids @> array[sqlc.narg(farm_id)::uuid])
  and (sqlc.narg(types)::text[] is null or a.record_types && sqlc.narg(types)::text[])
  and (sqlc.narg(cursor_at)::timestamptz is null
       or (a.at, a.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::bigint))
order by a.at desc, a.id desc
limit sqlc.arg(row_limit)::int;

-- name: HistoryCount :one
-- The number of listed rows HistoryRows filters to, without the cursor, and the instant of the oldest of them
-- ('epoch' when there is none), for the span of the "all" period.
select count(*)::bigint as total, coalesce(min(a.at), 'epoch'::timestamptz)::timestamptz as first_at
from audit_log a
where (a.action <> 'create' or a.voice_transcript is not null)
  and (sqlc.arg(owner)::bool
       or (a.farm_ids && sqlc.arg(farms)::uuid[]
           and a.action not in ('setup_change', 'series_create', 'series_age_change', 'series_close',
                                'user_change', 'password_reset', 'user_deactivate', 'user_reactivate')))
  and (sqlc.narg(from_at)::timestamptz is null or a.at >= sqlc.narg(from_at)::timestamptz)
  and (sqlc.narg(to_at)::timestamptz is null or a.at < sqlc.narg(to_at)::timestamptz)
  and (sqlc.narg(entry_id)::uuid is null or a.entry_id = sqlc.narg(entry_id)::uuid)
  and (sqlc.narg(user_id)::uuid is null or a.user_id = sqlc.narg(user_id)::uuid)
  and (sqlc.narg(farm_id)::uuid is null or a.farm_ids @> array[sqlc.narg(farm_id)::uuid])
  and (sqlc.narg(types)::text[] is null or a.record_types && sqlc.narg(types)::text[]);

-- name: HistoryUsers :many
-- The "Utilizator" filter: every user who authored an audit row the caller can see (any period, listed or not;
-- system rows have no user), by name.
select distinct u.id, u.name, u.role
from audit_log a
join app_user u on u.id = a.user_id
where (sqlc.arg(owner)::bool
       or (a.farm_ids && sqlc.arg(farms)::uuid[]
           and a.action not in ('setup_change', 'series_create', 'series_age_change', 'series_close',
                                'user_change', 'password_reset', 'user_deactivate', 'user_reactivate')))
order by u.name, u.id;

-- name: HistoryChipTypes :many
-- The record types that have a live record dated in the window on the scope farms (farm_id narrows to one farm),
-- from the record tables, plus ciclu / setari from the audit rows whose instant is in the window. from_day /
-- to_day are the window's days (both included), from_at / to_at the same window as instants; all null = the whole
-- history. Distinct ids, unordered (the caller sorts them in the S17 order).
select t::text as record_type
from (
  select case b.type when 'mortality' then 'mortalitate' when 'cull' then 'sacrificare'
                     when 'sexing_error' then 'eroare_sexare' when 'transfer' then 'transfer'
                     when 'placement' then 'populare' when 'sale' then 'vanzare' end as t
  from bird_event b
  where b.deleted_at is null and b.type <> 'adjustment'
    and (sqlc.arg(owner)::bool or b.farm_id = any(sqlc.arg(farms)::uuid[]))
    and (sqlc.narg(farm_id)::uuid is null or b.farm_id = sqlc.narg(farm_id)::uuid)
    and (sqlc.narg(from_day)::date is null or b.date >= sqlc.narg(from_day)::date)
    and (sqlc.narg(to_day)::date is null or b.date <= sqlc.narg(to_day)::date)
  union
  select 'oua' from egg_production g
  where g.deleted_at is null
    and (sqlc.arg(owner)::bool or g.farm_id = any(sqlc.arg(farms)::uuid[]))
    and (sqlc.narg(farm_id)::uuid is null or g.farm_id = sqlc.narg(farm_id)::uuid)
    and (sqlc.narg(from_day)::date is null or g.date >= sqlc.narg(from_day)::date)
    and (sqlc.narg(to_day)::date is null or g.date <= sqlc.narg(to_day)::date)
  union
  select 'hrana' from feed_allocation fa
  where fa.deleted_at is null
    and (sqlc.arg(owner)::bool or fa.farm_id = any(sqlc.arg(farms)::uuid[]))
    and (sqlc.narg(farm_id)::uuid is null or fa.farm_id = sqlc.narg(farm_id)::uuid)
    and (sqlc.narg(from_day)::date is null or fa.date >= sqlc.narg(from_day)::date)
    and (sqlc.narg(to_day)::date is null or fa.date <= sqlc.narg(to_day)::date)
  union
  select 'livrare' from feed_delivery fd
  where fd.deleted_at is null
    and (sqlc.arg(owner)::bool or fd.farm_id = any(sqlc.arg(farms)::uuid[]))
    and (sqlc.narg(farm_id)::uuid is null or fd.farm_id = sqlc.narg(farm_id)::uuid)
    and (sqlc.narg(from_day)::date is null or fd.date >= sqlc.narg(from_day)::date)
    and (sqlc.narg(to_day)::date is null or fd.date <= sqlc.narg(to_day)::date)
  union
  select 'pret' from feed_delivery fd
  where fd.deleted_at is null and fd.total_lei is not null
    and (sqlc.arg(owner)::bool or fd.farm_id = any(sqlc.arg(farms)::uuid[]))
    and (sqlc.narg(farm_id)::uuid is null or fd.farm_id = sqlc.narg(farm_id)::uuid)
    and (sqlc.narg(from_day)::date is null or fd.date >= sqlc.narg(from_day)::date)
    and (sqlc.narg(to_day)::date is null or fd.date <= sqlc.narg(to_day)::date)
  union
  select 'cantarire' from weighing w
  where w.deleted_at is null
    and (sqlc.arg(owner)::bool or w.farm_id = any(sqlc.arg(farms)::uuid[]))
    and (sqlc.narg(farm_id)::uuid is null or w.farm_id = sqlc.narg(farm_id)::uuid)
    and (sqlc.narg(from_day)::date is null or w.date >= sqlc.narg(from_day)::date)
    and (sqlc.narg(to_day)::date is null or w.date <= sqlc.narg(to_day)::date)
  union
  select x from audit_log a, unnest(a.record_types) as x
  where x in ('ciclu', 'setari')
    and (sqlc.arg(owner)::bool
         or (a.farm_ids && sqlc.arg(farms)::uuid[]
             and a.action not in ('setup_change', 'series_create', 'series_age_change', 'series_close',
                                  'user_change', 'password_reset', 'user_deactivate', 'user_reactivate')))
    and (sqlc.narg(farm_id)::uuid is null or a.farm_ids @> array[sqlc.narg(farm_id)::uuid])
    and (sqlc.narg(from_at)::timestamptz is null or a.at >= sqlc.narg(from_at)::timestamptz)
    and (sqlc.narg(to_at)::timestamptz is null or a.at < sqlc.narg(to_at)::timestamptz)
) as chips(t)
where t is not null;

-- name: HistoryEntryHead :one
-- The banner inputs of the one-record view: the entry's record date, its farm's name and the summary of its latest
-- audit row that has one (D178: Istoric names a save as the Jurnal does). No row when the entry does not exist or
-- the caller (not the owner) has neither its farm nor its peer farm.
select e.date, f.name as farm_name,
       coalesce((select a.summary
                 from audit_log a
                 where a.entry_id = e.id and a.summary is not null
                 order by a.at desc, a.id desc
                 limit 1), '')::text as summary
from entry e
join farm f on f.id = e.farm_id
where e.id = sqlc.arg(entry_id)::uuid
  and (sqlc.arg(owner)::bool
       or e.farm_id = any(sqlc.arg(farms)::uuid[])
       or e.peer_farm_id = any(sqlc.arg(farms)::uuid[]));
