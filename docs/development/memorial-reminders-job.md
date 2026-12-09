# Memorial reminders job (Cloud Run Job + Cloud Scheduler)

Status: **code implemented 2026-12-09; not deployed.** This page is the hand-off
for infrastructure; it creates nothing.

## What runs

`go run ./services/appService/cmd/memorialreminders` (binary
`memorialreminders`) performs one pass:

1. plan memorial entries that have a reminder but no plan (step J-2),
2. claim due entries one at a time with `FOR UPDATE SKIP LOCKED`, write the
   notification inbox row and roll the plan in one transaction (J-3..J-6),
3. push created rows after commit (best effort, J-7),
4. log `planned, claimed, sent, skipped_late, already_sent, failed, overdue_1h`
   and exit 0; a config/DB failure exits non-zero (J-8).

It is safe to rerun: `notifications` has `UNIQUE (user_id, idempotency_key)` and
the job writes one row per `(memorial, anniversary)`.

## Scheduling

- Cloud Scheduler cron `0 * * * *` (UTC, every hour at minute 0) → Cloud Run Job
  `memorial-reminders`, HTTP target none (Job execution trigger).
- One execution per hour; set the Job task timeout to at least 10 minutes (the
  binary's deadline is 9 minutes) and `maxRetries` ≥ 1 so a crashed pass is
  retried. A rerun cannot duplicate inbox rows.
- Do not overlap runs: the store skips locked rows, but a scheduled overlap
  wastes quota. Use Scheduler's default "no overlap" behaviour.

## Configuration

- `CONFIG_PATH` points at the deployed config (the same shape as
  `services/appService/config/config.dev.yaml`).
- `SECRETS_PROVIDER=gcp` + `GOOGLE_CLOUD_PROJECT=<project>` resolves the config's
  `*_secret` names from Secret Manager (the same shared resolver the service
  uses). A Cloud Run Job sets `CLOUD_RUN_JOB` (and `CLOUD_RUN_EXECUTION`), not
  `K_SERVICE`; any of those set with an empty provider is an error, so the job
  refuses dev plaintext secrets. Locally (none of them set) empty keeps the dev
  map; any other provider value fails closed.
- `notification.push.enabled=true` requires `provider`, `project_id` and ADC:
  a missing value or credential fails the run at startup (Cloud Run retries it
  and an operator sees the error). With push disabled the job uses a no-op
  sender and keeps writing the inbox.
- `memorial.reminder.plan_batch` (default 200) and
  `memorial.reminder.max_per_run` (default 20000) bound one pass. A run that
  stops at `max_per_run` logs a warning; the rest waits for the next hour.

## IAM and networking

- The Job's service account needs Cloud SQL connect (if the DB is Cloud SQL) and
  `roles/firebasecloudmessaging.admin` (or the narrower FCM send permission) for
  `https://fcm.googleapis.com/v1/projects/{project}/messages:send`.
- Application Default Credentials come from the runtime service account; FCM
  scope is `https://www.googleapis.com/auth/firebase.messaging`.
- Egress to `fcm.googleapis.com` and the database. No inbound route.

## Before enabling

- Firebase project + APNs key exist (A-1); `notification.push.enabled=true` with
  a project id.
- The notification inbox feature is deployed (migration `0042` applied).
- Physical-device QA has run (see memorial `tasks.md` Phase 10 / tenant QA).
