# Assumptions — notification

Version: 1.2
Last updated: 2026-12-09
Module: `notification`

> See `changelog.md` in this folder for the version history of this spec. A row is never deleted;
> a wrong assumption becomes `Wrong <date> → TD-n`.

| ID | Assumption | Basis | Affects (R-n, paths) | Confirm with | Status |
|---|---|---|---|---|---|
| A-1 | A Firebase project exists per environment and the owner registers it; the APNs key is uploaded to Firebase. Dev may run with `notification.push.enabled = false`. | ADR-0001 Follow-ups; no Firebase project in the repo or config | FR-NTF-004, AC42–AC53; Phase 7 device QA | anh Đức (owner) | Open |
| A-2 | Scale stays under 10,000 accounts, 1,000 notifications per account and 10 registered devices per account in the first year. | ADR-0001 constraints; product §2.5 | NFR-NTF-03, AC30; index and page-size choices | anh Đức (owner) | Open |
| A-3 | `users.timezone` (migration `0041`) is the account time zone, always a valid IANA name, default `Asia/Ho_Chi_Minh`; the profile route validates every write. | `migrations/0041_memorial_reminders.sql`; profile spec v1.6 AC32–AC36 | AC2, AC11; month pages | — (code checked 2026-12-09) | Confirmed 2026-12-09 |
| A-4 | The access token carries a `sid` claim, and `user_sessions.session_id` is `UNIQUE NOT NULL`, so a push token can be bound to the session that registered it. | `pkg/jwt` claims; `migrations/0001_register_onboarding.sql`; logout handler | AC27, AC32; token FK | — (code checked 2026-12-09) | Confirmed 2026-12-09 |
| A-5 | The app registers its push address after sign-in and calls the delete route before sign-out; a missed delete is still harmless because dispatch joins active sessions. | ADR-0001; design Step T-4 | FR-NTF-007, AC31–AC32 | iOS/Android clients (via Tech Lead) | Open |
| A-6 | The FCM driver can use `google.golang.org/api` and `golang.org/x/oauth2`, already in `go.mod`; no new vendor SDK is needed. | `go.mod` (checked 2026-12-09) | AC50–AC51; `go.mod` direct dependency | — (code checked 2026-12-09) | Confirmed 2026-12-09 |
| A-7 | `notifications.title`/`body` are stored in Vietnamese only in v1; every client displays the stored text and no translation is done on the server. | Product §3.1.1 copy; no localization requirement in ADR-0001 | AC7, AC48, AC54; TD-4 | anh Đức (owner) | Open |

## Why these are assumptions, not product rules

A-1, A-2, A-5 and A-7 are build/operations choices: a Firebase project, a scale ceiling, client
calling order, and one stored language. None of them changes what the product promises; the product
rules stay in `docs/product/notification/product.md`. A-3, A-4 and A-6 are facts verified in the
repository, recorded so a later change to the session or time-zone model is caught.
