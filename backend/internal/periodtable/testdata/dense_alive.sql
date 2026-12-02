-- The oracle of TestLeafAliveMatchesDenseView (scope_seeded_test.go): the dense
-- per-section view's alive at the end of each day, for the leaves of farm $1
-- over [$2, $3]. Production code never reads the dense views (ARC-6: they stop
-- at the database's own today); this test file keeps it out of the *.go grep.
select d.section_id, d.sex::text as sex, d.date, d.alive_end
from v_section_sex_day d
where d.farm_id = $1
  and d.date between $2::date and $3::date
  and not exists (select 1 from section c where c.parent_id = d.section_id)
order by d.section_id, d.sex, d.date
