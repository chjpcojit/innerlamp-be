# Changelog — InnerLamp API contract

Tracks the history of `info.version` in `openapi.yaml` (and its copy under `web/docs/public/`).
Newest first. Platform specs cite the version they were written against in their `Contract:` header.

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
