# Changelog — notification spec

Tracks version history for `requirements.md`, `design.md`, `flow.md`, `tasks.md`,
`assumptions.md`, `tech-debt.md` and `gherkin/*.feature` in this folder. They change together as
one spec unit. Newest version first.

## v1.3 — 2026-12-09

Review vòng 1 fixes; code implemented, pending merge. Contract **4.2.0** (MINOR: one new error).

- `requirements.md`: AC28b mới — token đang thuộc tài khoản khác **có session active** trả `409
  PUSH_TOKEN_CONFLICT`, không đổi chủ; AC28 chỉ move khi session cũ revoked/expired. AC45 làm rõ:
  chỉ `UNREGISTERED` hoặc `INVALID_ARGUMENT` **gắn token** (errorCode/fieldViolations) mới xoá token;
  bare 404, payload `INVALID_ARGUMENT`, credential/quota/5xx giữ token (AC46). Status implemented.
- `design.md`: status implemented; index unread gồm `created_at`; 409 trong bảng lỗi; bước T-2 nêu
  điều kiện conflict.
- `gherkin/push.feature`: AC28 tách move/conflict; AC45 tách token-attributed vs payload/bare 404.
- `test-cases.md`: NTF-T-02 (409 rồi move sau revoke), NTF-D-06 (payload/bare 404 giữ token),
  NTF-F-06 (bảng phân loại mới).
- `openapi.yaml` + `web/docs/public/openapi.yaml`: **4.1.0 → 4.2.0**, `409 PUSH_TOKEN_CONFLICT`
  cho `PUT /v1/users/me/push-tokens`; hai bản byte-identical.
- `impact.md`: bản P1c (C-level/B-level, phạm vi, rollback, test).
- `tasks.md`: version 1.3, status implemented, tick các mục còn lại (trừ OKF/device QA).

## v1.2 — 2026-12-09

Contract published by the Tech Lead; no AC or persistence change. One design correction (no-store
order) makes the design match AC9.

- `docs/specs/api/openapi.yaml` + `web/docs/public/openapi.yaml`: **v4.0.0 → v4.1.0** (MINOR) with
  the eight operations, the notification schemas/envelopes, three rate-limit responses and the
  `NotificationId` parameter; both copies byte-identical, `openapi-spec-validator` pass.
- `requirements.md`, `design.md`, `tasks.md`: version 1.2; contract pointers say v4.1.0 and the
  hand-off is done. AC1–AC57, the persistence table and all rules are unchanged. A note records the
  rate-limit split (read / write / token) for the eight routes.
- `flow.md`, `assumptions.md`: version 1.2 only; no diagram or assumption changed.
- Review correction (no AC change): `no-store` is outermost so `401`/`429` carry it (AC9); C-4, the
  authn section and the route task updated. The profile-route order (no-store innermost) does not
  satisfy AC9 for notification errors and must not be copied.
- `tech-debt.md`: TD-3 resolved 2026-12-09 (v4.1.0); TD-1, TD-2, TD-4 unchanged.
- `docs/specs/api/changelog.md`: v4.1.0 entry.
- No memorial change: Phase 10 is an internal job (no route, no response field); memorial API and
  schemas keep their v4.0.0 shapes. The idempotency key remains `memorial:<id>:<YYYY-MM-DD>`.
- Reason: Chưởng Môn relayed the owner's request to continue after the memorial merge; the Tech
  Lead wrote the contract.
- Follow-ups: implementation (tasks.md Phases 1–7), Firebase project + APNs key (A-1).

## v1.1 — 2026-12-09

Q-1, Q-2 and Q-3 confirmed by the product owner on 2026-12-09, exactly as recommended in v1.0. No
code, no contract edit, no commit.

- `requirements.md`: status and scope point to the settled decisions; AC18 (mark-all covers every
  unread notification, including months not loaded) and AC20 (opening the list does not mark read)
  lose their `⚠️` markers and carry `confirmed 2026-12-09`; out-of-scope retention says no cleanup
  job in v1; "Open questions" becomes a resolved table with Q-1…Q-3 and the date.
- `design.md`: state machine and deliberately-stubbed retention say indefinite in v1 (Q-2); the
  AC20 test-plan row loses `@wip`; known gaps keep only A-1, the retention job (TD-2) and memorial
  Phase 10.
- `tasks.md`: Spec v1.1; the open list drops Q-1…Q-3; the read-state task implements AC18/AC20
  instead of waiting; the Phase 7 confirm item becomes a verification item; deferred retention
  points to TD-2.
- `assumptions.md`, `flow.md`: version only; no content change (flow diagrams already show the
  confirmed behavior).
- `tech-debt.md`: TD-2 stays open for a future policy; its reason now records the 2026-12-09
  decision and the due date moves to 2027-06-30.
- `gherkin/inbox.feature`: removed `@wip` from the AC18 and AC20 scenarios; AC18 now states that
  only the December page was loaded and November is still marked; all scenarios parse.
- Product layer: `docs/product/notification/product.md` v1.1 and its changelog record the decisions;
  BR-NTF-03, NFR-NTF-06, the data table, the traceability notes and Appendix A are updated.
- Memorial marker: `docs/specs/features/memorial/` v4.5 now says feature notification has spec v1.0
  (2026-12-09) and Phase 10 still has no code (requirements/design/tasks/flow updated).
- Resolved: Q-1 → opening the list does not mark read (2026-12-09); Q-2 → indefinite retention in
  v1, no cleanup job (2026-12-09); Q-3 → mark-all covers every unread notification (2026-12-09).
- Upstream: product `notification` v1.1; ADR-0001/0002 unchanged.
- Reason: product owner decisions relayed by Chưởng Môn, 2026-12-09.
- Follow-ups outside this folder: contract (Tech Lead), Firebase project/APNs (owner), memorial
  Phase 10 code, iOS/Android FCM integration, website list UI.

## v1.0 — 2026-12-09

Initial **prospective** spec for the shared notification inbox and push feature (ADR-0001), the
first producer being the memorial reminder job (ADR-0002). No code, no contract edit, no commit.

- `requirements.md`: new. Header (prospective, `be`, product `notification` v1.0, contract
  hand-off). Scope and product constraints. US-NTF-01…08 with AC1–AC57 in EARS; contract surface
  table for eight operations (not in `openapi.yaml` yet); persistence table for migration `0042`;
  out of scope; Q-1…Q-3 and A-1.
- `design.md`: new. Constraints C-1…C-10; components; full schema (`notifications`,
  `user_push_tokens`, `users.push_notifications_enabled`); seven Step-by-step Flows, six with a
  Mermaid sequence diagram (settings is two single calls); read-state diagram; error mapping;
  layer/contract/config/lifecycle/authn/observability; test plan; stubs and known gaps.
- `flow.md`: new. Seven diagrams mirroring the seven Step-by-step Flows (list, mark read, token
  register/delete, settings, producer + dispatch, memorial integration, delete by target).
- `tasks.md`: new. Status `Spec only`; Phases 1–7 (domain, migration, repository, usecase/HTTP,
  `pkg/push` + FCM, dispatch/integration, verification/device QA); all items `[ ]`; deferred list.
- `assumptions.md`: new. A-1…A-7; A-3/A-4/A-6 confirmed from code, A-1/A-2/A-5/A-7 open.
- `tech-debt.md`: new. TD-1 (no push queue), TD-2 (retention job, Q-2), TD-3 (contract not written),
  TD-4 (one stored language).
- `gherkin/inbox.feature`, `gherkin/push.feature`, `gherkin/producer.feature`: new; every AC has a
  scenario or a stated reason, with `@wip` on Q-1/Q-3 cases.
- Product layer: `docs/product/notification/product.md` v1.0, `changelog.md`, and
  `rules/month-bucket.json` (10 cases) written in the same change.
- Upstream: ADR-0001 and ADR-0002 (both Accepted 2026-10-14); product `memorial` v2.1;
  `docs/specs/features/memorial/` v4.4 (AC40–AC45, Phase 10).
- Resolved: none.
- Reason: the memorial reminder job is blocked by ADR-0001's missing feature spec; the product owner
  asked to continue after PR #67 merged, and this spec unblocks memorial Phase 10.
- Follow-ups outside this folder: Tech Lead writes the eight operations in
  `docs/specs/api/openapi.yaml` (+ `web/docs/public/openapi.yaml`, version bump); Firebase project
  and APNs key (owner); Cloud Run job `memorial-reminders` + Cloud Scheduler (infrastructure);
  memorial Phase 10 code (memorial `tasks.md`); iOS/Android FCM integration; website list UI. The
  memorial spec v4.4 `Pending` marker still says this folder does not exist; update it to point here
  when this spec is accepted (memorial ACs unchanged).
