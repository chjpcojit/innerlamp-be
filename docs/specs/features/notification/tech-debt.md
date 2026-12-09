# Tech debt — notification

Version: 1.3
Last updated: 2026-12-09
Module: `notification`

> See `changelog.md` in this folder for the version history of this spec. A row is never deleted;
> a resolved row keeps its ID and gets `Resolved <date> (<sha / task>)`.

| ID | Debt | Level | Why taken | Impact / risk | Fix | Status | Target | Owner | Due |
|---|---|---|---|---|---|---|---|---|---|
| TD-1 | `[quick]` Push is sent inline after commit, with no queue, retry or dead-lettering. | Medium | ADR-0001 chose the smallest moving parts at <10k users; a failed push degrades to "seen next time the app opens". | A transient FCM outage loses the push for that notification; the inbox row is intact. | Move producers to Pub/Sub/Cloud Tasks + worker; owner Tech Lead; due 2027-03-31 | Open | — | Tech Lead | 2027-03-31 |
| TD-2 | `[wait]` No age-based retention and no cleanup job; notifications stay until their target or the account is deleted. | Low | Q-2 was answered on 2026-12-09: keep indefinitely in v1; a cleanup job now would delete history the product still wants. | Storage grows with read notifications; the month list can scroll back indefinitely. | Add a retention job only when a horizon is chosen; owner Tech Lead; due 2027-06-30 | Open | — | Tech Lead | 2027-06-30 |
| TD-3 | `[wait]` ~~The eight HTTP operations are not in `docs/specs/api/openapi.yaml`; clients cannot integrate yet.~~ Contract published v4.1.0. | Medium | This change is spec-only by instruction; the Tech Lead owns the contract after acceptance. | Implementation must still match the published shapes, but clients can integrate. | Tech Lead writes the contract and bumps `openapi.yaml` + `web/docs/public/openapi.yaml`; owner Tech Lead; due 2026-12-16 | Resolved 2026-12-09 (v4.1.0) | — | Tech Lead | 2026-12-16 |
| TD-4b | `[quick]` Logout does not delete the session's `user_push_tokens` row; it stays until the client DELETE or the hourly prune. | Medium | The logout use case has no token repository yet; adding it touches the login use case and its tests. The row's session is revoked immediately, so dispatch (which joins active sessions) already stops. | During the ≤1-hour window before `PruneInactiveSessions`, a different account may claim the address (allowed only after the old session is revoked) and the stale row stays visible to the old account until pruned. No push is sent through a revoked session. | Add `DeleteBySession` and call it from logout. Target: Prod. Owner: Luyện Khí. Due: 2026-12-31. Status: Open. Prune at job start is the backstop. | Open | Prod | Luyện Khí | 2026-12-31 |
| TD-4 | `[quick]` `title`/`body` are stored in Vietnamese only; there is no localized variant or translation key. | Low | The product is Vietnamese-first and v1 has one producer; a translation model would add columns and a review process now. | A future English or other-language UI shows Vietnamese notification text. | Add a locale column or render from a typed payload when a second language is required; owner Product + Tech Lead; due 2027-06-30 | Open | — | Product + Tech Lead | 2027-06-30 |

## Notes

- TD-1 is the accepted ADR-0001 trade-off, not an accident; revisit when a run exceeds ~10k sends or
  push failures become user-visible.
- TD-2 is a deliberate v1 choice, not an unanswered question: Q-2 confirmed indefinite retention on
  2026-12-09; the inbox and read state do not depend on a cleanup job.
- TD-3 was a hand-off, not a design gap; the contract was published at v4.1.0 on 2026-12-09.
- TD-4 is recorded because the product copy table is Vietnamese; it is not a bug in v1.
- TD-4b is the residual from review vòng 2 (called TD-4 there; the ID moved because TD-4 is
  localization). It does not block the current merge: logout revokes the session and dispatch stops;
  the prune job removes the row within an hour.
