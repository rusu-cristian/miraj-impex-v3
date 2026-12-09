---
name: home-alerts-trust-boundary
description: Trust boundary for GET /api/home and alerts (M8) - where role and farm filtering happen and which tests cover it
metadata:
  type: project
---

GET /api/home (internal/home) takes no params (checkParams rejects any with unknown_field), uses only the session Principal. Farm scope = farms.BuildBootstrap (owner: all; others: Principal.FarmIDs via user_farm). Everything else (alerts.ForFarm, reports.BuildStock, farms.BuildFarmCard, series.BuildTrack) takes farm ids from that list or from the Principal; the one new sqlc query set (db/queries/alerts.sql) takes farm_id / farm_ids[] only from server refs.

Role filtering is by response type (sealed Response interface: OwnerHome / ManagerHome / VetHome / ViewerHome / NoFarmHome) and by alerts.kindsOf(role); unpriced is read only for the owner (ReadUnpriced) and Items skips KindUnpriced outside ViewFarm. Summary alerts (farms/summary.go alertItems) rely on the service's CanSeeFarm / sectionFor check plus kindsOf.

Tests: home/build_seeded_test.go (walkKeys price walk is real, obj is an alias), cmd/api matrix checkHome (weak: matrix farms have almost no alert data, no active series so no track), TestM8HomeContract (priceKeys also scans string values).

**Why:** M8 round 1 found no exploitable issue; only minor test-strength gaps (seeded viewer/vet tests do not assert stock farms or track lanes exclude the other farm).

**How to apply:** when a new home block or alert kind is added, check it is added to the right role type and to kindsOf, and that a seeded test covers a role with a strict farm subset.
