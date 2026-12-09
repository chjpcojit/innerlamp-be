# Changelog — notification product spec

## v1.1 — 2026-12-09

Q-1, Q-2 and Q-3 confirmed by the product owner on 2026-12-09; no behavior change beyond the
already-recommended defaults.

- BR-NTF-03: opening the list does not mark anything read (Q-1); "Đọc tất cả" covers every unread
  notification of the account, including months not loaded (Q-3); read notifications are kept
  indefinitely in v1, with no time-based deletion (Q-2).
- FR-NTF-002: removed the two `⚠️ Not confirmed` notes; the scenarios are now the settled behavior.
- NFR-NTF-06 and the data table: retention is indefinite in v1; TD-2 in the backend spec tracks a
  future policy.
- Appendix A: no open questions; the three decisions are recorded with the date.
- Platforms to follow up: Backend (spec v1.1), Website, iOS, Android — all still `planned`; no
  behavior beyond the confirmed defaults.

## v1.0 — 2026-12-09

First product spec for the notification inbox and push feature (Thông báo), platform-agnostic across
Backend, Website, iOS and Android. Prospective: no platform has built it yet.

- Added `BR-NTF-01…10`, `FR-NTF-001…008`, `NFR-NTF-01…07`.
- Added the copy table in §3.1.1: the memorial reminder copy is quoted from
  `docs/product/memorial/product.md@2.1` §3.1.1; the inbox, settings, empty/error and permission
  copy is drafted for review.
- Added `rules/month-bucket.json` (10 cases) for the calendar month of a notification in the
  account's time zone, including two DST-changing zones.
- Decisions carried from ADR-0001/0002 and memorial v2.1: one inbox on all platforms; push only on
  iOS/Android; one account switch that turns off push only; kept until read and beyond; one month
  per load; push text is relationship-only; one reminder per entry and anniversary; sign-out stops
  push; deleted target removes its notifications.
- Open: Q-1 (when is a notification read), Q-2 (retention horizon after read), Q-3 (scope of "mark
  all read") — each with a recommendation in Appendix A.
- Platforms to follow up: Backend (implementation spec `docs/specs/features/notification/`),
  Website (list, badge, settings), iOS and Android (list, FCM, permission, token, deep link).
- Contract hand-off: the backend contract needs eight operations (list, unread count, mark one/all,
  notification settings read/update, push token register/delete). The contract owner writes them;
  this spec does not restate their shape.
