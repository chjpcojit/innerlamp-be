# Changelog — InnerLamp API contract

Tracks the history of `info.version` in `openapi.yaml` (and its copy under `web/docs/public/`).
Newest first. Platform specs cite the version they were written against in their `Contract:` header.

## v4.2.0 — 2026-12-09

Thay đổi tương thích ngược (MINOR): thêm một mã lỗi cho `PUT /v1/users/me/push-tokens`.

- `409 PUSH_TOKEN_CONFLICT` (`details.field = "token"`): token đang thuộc tài khoản khác có session còn hoạt động; không đổi chủ sở hữu. Việc chuyển token chỉ xảy ra khi session cũ đã revoke/hết hạn (AC28b).
- `notification` spec v1.3: làm rõ AC45 — chỉ `UNREGISTERED` hoặc `INVALID_ARGUMENT` **gắn token** mới xoá token; bare 404, payload `INVALID_ARGUMENT`, credential/quota/5xx giữ token.


## v4.1.0 — 2026-12-09

**MINOR — thêm 8 operation và các schema cho hộp thông báo + push; không đổi operation hay schema
hiện có.** Không có thay đổi nào cho `Memorial`: nhắc giỗ Phase 10 là job nội bộ, không thêm route
và không đổi response memorial (memorial v4.5, AC40–AC45).

- **Notifications** (`docs/specs/features/notification/` v1.2; AC1–AC33):
  - `GET /v1/notifications` — một tháng lịch trong `users.timezone`, keyset `(created_at, id)`;
    `limit` mặc định 50, chặn ở 100 (sai → `INVALID_LIMIT`); `cursor` mờ ≤512 ký tự (sai hoặc không
    khớp tháng → `INVALID_CURSOR`); response `{items, month, has_more, next_cursor}`.
  - `GET /v1/notifications/unread-count` — `{unread_count}`, `0` không `null`.
  - `POST /v1/notifications/{id}/read` — `{id, read_at}`, idempotent; id lạ hoặc của người khác cùng
    `404 NOTIFICATION_NOT_FOUND`.
  - `POST /v1/notifications/read-all` — `{updated}`, gồm mọi tháng (Q-3).
  - `GET`/`PATCH /v1/users/me/notification-settings` — `{push_enabled}`, mặc định `true`; PATCH chỉ
    nhận đúng field đó, sai → `VALIDATION_ERROR` với `details.field = "push_enabled"`.
  - `PUT`/`DELETE /v1/users/me/push-tokens` — `{token, platform, device_name?}` →
    `{registered: true}`; `DELETE` nhận `{token}` trong **body** (không bao giờ trong URL) →
    `{deleted}`. Token gắn với `sid` của access token; đăng xuất không cần field mới.
- **Schema mới:** `Notification` (`target` là `{type, id}` hoặc `null`; **không** trả
  `target_type`/`target_id` phẳng, `user_id`, `idempotency_key` hay địa chỉ push),
  `NotificationTarget`, `NotificationPage`, `UnreadCount`, `MarkReadResponse`, `ReadAllResponse`,
  `NotificationSettings`, `PushTokenRequest`, `PushTokenResponse`, `PushTokenDeleteRequest`,
  `PushTokenDeleteResponse` và envelope tương ứng.
- **Lỗi mới:** `NOTIFICATION_NOT_FOUND` (404, dùng chung cho id không tồn tại, của người khác hoặc
  không phải số nguyên dương), `INVALID_LIMIT`, `INVALID_CURSOR` (400, `details.field`). Dùng lại
  `VALIDATION_ERROR`, `UNAUTHORIZED`, `RATE_LIMITED`, `INTERNAL_ERROR`, `PAYLOAD_TOO_LARGE`.
- **Bảo mật/cache:** cả 8 operation dùng `bearerAuth`; `user_id`/`sid` chỉ lấy từ token. Mọi response
  (kể cả lỗi) có `Cache-Control: no-store`; ba ngân sách riêng `notification.rate_limit.read`
  (120/phút), `.write` (60/phút), `.token` (10/phút); vượt → `429 RATE_LIMITED` + `Retry-After`.
- **Dev note:** `no-store` phải là lớp **ngoài cùng** (đặt trong auth/rate-limit thì `401`/`429`
  thiếu header, trái AC9); `items` phải marshal `[]` không phải `null`; mốc thời gian RFC 3339 UTC,
  `target_date` là `YYYY-MM-DD`.
- **Không đổi:** operation/schema memorial, auth, profile và các route khác; không mở `/v2`.
- Spec: `docs/specs/features/notification/` v1.2 (chỉ con trỏ contract; AC không đổi).
- Kiểm: `openapi-spec-validator` pass trên cả hai bản; hai bản byte-identical.

## v4.0.0 — 2026-12-08

**MAJOR (breaking) cho `Memorial`; thêm field cho `Profile`.** Product chưa phát hành nên bỏ field cũ ngay trên `/v1`,
không mở `/v2` và không giữ field "nhận rồi bỏ qua" (memorial v4.0; product §2.7).

- **Memorial** (`docs/specs/features/memorial/` v4.3; AC9, AC12, AC17a, AC17b, AC18):
  - `MemorialRequest.reminder` chỉ còn `{days_before, time}`, ghi qua **`MemorialReminderRequest`** với enum
    `days_before` = `0/1/3/7` và `time` = `06:00/07:00/12:00/19:00`.
  - Bỏ `reminder.timezone` và `add_to_os_reminder` khỏi request và response; gửi lại hai field này bị từ chối
    `400 VALIDATION_ERROR` như field lạ.
  - `Memorial.reminder` dùng schema đọc rộng hơn (0–30 ngày, `HH:mm`) vì **AC17a** yêu cầu trả nguyên giá trị đã lưu
    trước v4.0 cho tới khi người dùng lưu lại; schema ghi vẫn strict.
  - `PUT /v1/memorials/{id}` là thay thế toàn bộ; **thiếu `reminder` = tắt nhắc**. Response **không** trả
    `next_reminder_at`/`next_anniversary_date` (kế hoạch là nội bộ).
  - Mô tả `death_leap_month`: `null` khi có `death_date`; client khôi phục cờ nhuận bằng cách đổi `death_date`
    dương → âm (product Appendix B mục 1).
- **Profile** (`docs/specs/features/profile/` v1.6; AC32–AC36):
  - `Profile.timezone` **bắt buộc**, `string`, `maxLength: 64`, mặc định `Asia/Ho_Chi_Minh`; luôn có trong mọi
    response `Profile` (kể cả response của route avatar).
  - `ProfileUpdateRequest.timezone` optional, `string`, **không nhận `null`**; `null`/rỗng/`"Local"`/IANA không hợp lệ
    trả `400 VALIDATION_ERROR` với `details.field = "timezone"` và không đổi field nào.
  - Sau khi lưu `timezone`, server tính lại kế hoạch nhắc của mọi mục có nhắc; lỗi tính lại trả `500 INTERNAL_ERROR`
    nhưng `timezone` đã lưu vẫn giữ, kế hoạch cũ không đổi; gửi lại cùng giá trị sẽ tính lại.
- **Contract fix:** `Profile.full_name` và `ProfileUpdateRequest.full_name` nay có trong schema. Handler đã phục vụ
  hai field này từ profile v1.5 nhưng contract thiếu; không đổi hành vi.
- **Contract lint:** bỏ `allowReserved: true` không hợp lệ trên path parameter của `GET /static/images/{path}`
  (OpenAPI 3.1 chỉ cho `allowReserved` ở query parameter); không đổi hành vi hay URL. `openapi-spec-validator`
  pass trên cả hai bản.
- **Version note:** trước thay đổi này hai file ở `3.1.0` (thêm route ảnh memorial, 2026-11-16) nhưng lần tăng đó không có entry
  trong changelog này; entry `v3.1.0` bên dưới được ghi bù. Thay đổi lần này là MAJOR → **4.0.0**.
- Spec: `docs/specs/features/memorial/` v4.3, `docs/specs/features/profile/` v1.6.

## v3.1.0 — 2026-11-16 (backfilled 2026-12-08)

- **Memorial**: thêm `PUT /v1/memorials/{id}/photo` và `DELETE /v1/memorials/{id}/photo` (multipart, 5 MiB,
  JPEG/PNG/WebP, `413 PHOTO_TOO_LARGE`, `415 PHOTO_UNSUPPORTED_TYPE`); `photo_url` không còn "luôn `null`".
  MINOR — thêm path và mô tả, không phá vỡ client cũ.
- Nguồn: commit `c13b539`; spec `docs/specs/features/memorial/` v4.3.

## 2026-11-15 — documentation only, no version bump

- `DharmaTalkDetail.audio_url` is now documented as an **absolute** public `http(s)` URL with `HEAD`,
  byte-range and CORS delivery; clients pass it straight to their player and never prefix a host.
- Described the dev `/static/audio/` route and the production `server.audio_base_url` / object-storage
  path. No path, schema field or error code changed, so `info.version` stays **3.0.0**.

## 2026-11-14 — documentation only, no version bump

- `servers:` and every example URL now use the local development ports **8082** (appService) and
  **8083** (backofficeService), matching `config.dev.yaml` and `make urls`. Before this entry both
  files still said 8080/8081.
- No path, schema, field or error code changed, so `info.version` stays **3.0.0**.

## v3.0.0 — 2026-10-27

- **Lamp**: `POST /v1/lamps` `recipient` becomes optional and nullable; a blank or absent recipient is
  stored as `null` ("all beings"). `GET /v1/lamps` items gain `is_mine`. MAJOR because `recipient`
  can now be `null`.
- Spec: `docs/specs/features/lamp/` v2.1, product `docs/product/lamp/product.md` v1.0.
- Commit: `e90169e`.

## v2.2.0 — 2026-10-17

- **Calendar**: public `GET /v1/calendar/events`, plus `is_major`, `sort_order` and `recurrence` on a
  calendar event; deity "vía" events are derived from the calendar. Backward-compatible, MINOR.
- Spec: `docs/specs/features/calendar/` v3.2, product `docs/product/calendar/product.md` v1.2.
- Commit: `3af0844`.

## v2.1.1 — 2026-10-16

- `info.version` pinned at 2.1.1 and the contract versioning rule written down (MAJOR for a breaking
  change, MINOR for an addition). Commit: `7214104`.

## Before v2.1.1

Not reconstructed here. The contract predates this changelog; use the git history of
`docs/specs/api/openapi.yaml` and the feature changelogs under `docs/specs/features/*/changelog.md`.
