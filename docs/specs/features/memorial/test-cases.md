# Test cases — memorial (Phase 7–9: hợp đồng nhắc v4.0 + lập kế hoạch)

Version: 1.1
Last updated: 2026-12-09
Status: **Verified 2026-12-09 — 43/43 case trong scope PASS.** Phase 8–9 + vector AC46 đã chạy trên code hiện tại; **không có bug feature**. Hai clause vẫn NOT RUN vì Phase 10/notification chưa có: AC34 "không tạo notification trong request", AC22 "xoá lời nhắc khỏi inbox cùng transaction"; nhánh "đầu lượt job" của AC39 cũng NOT RUN (G1/G3).
Worktree: `/Users/chjpcoj/Documents/Programming/Go/workspaces/src/innerlamp-memorial`, branch `feat/memorial-reminders` (code chưa commit, trên HEAD `fe64576`).
Nguồn: `requirements.md` v4.3, `design.md` v4.3, `tasks.md` v4.3, product `docs/product/memorial/product.md` v2.1, contract `docs/specs/api/openapi.yaml` v4.0.0.

> Đã verify trên build hiện tại (working tree, chưa commit). Toàn bộ lệnh và output tóm tắt ở §"Lần chạy"; case NOT RUN ghi rõ lý do. Không case nào được đánh PASS mà không có test chạy.

## Phạm vi

| Trong phạm vi | Ngoài phạm vi |
|---|---|
| AC9, AC12, AC17a, AC17b, AC22 (phần dữ liệu), AC34–AC39, AC46 | AC40–AC45 (job gửi nhắc, Phase 10 — chặn bởi feature notification) |
| Phase 7 (vector `death-date-conversion.json`, mô tả contract) | AC25–AC32 (ảnh, Phase 6) |
| Phase 8 (contract nhắc v4.0) | AC1–AC8, AC10, AC11, AC13–AC16, AC18–AC21, AC23–AC24 (đã có test v1; chỉ chạm khi case hồi quy) |
| Phase 9 (lập kế hoạch nhắc) | Phần xoá lời nhắc khỏi inbox trong AC22 (Phase 10, xem gap G1) |

## Quy ước

- **ID:** `MEM-P8-nn` (contract), `MEM-P9-nn` (lập kế hoạch), `MEM-VEC-nn` (vector AC46).
- **Loại:** `API` = handler/HTTP (httptest hoặc binary thật), `DB` = repository trên Postgres thật, `UNIT` = hàm thuần `domain`, `E2E` = binary thật + Postgres testcontainers.
- **Ưu tiên:** `P0` = AC không thể pass nếu case fail; `P1` = hành vi chính, lỗi người dùng thấy được; `P2` = biên/hiếm, không chặn phát hành một mình.
- **Tự động:** mọi case đều automatable; không có case manual/exploratory trong phạm vi này.
- **"Plan"** = cặp cột `next_reminder_at` (UTC instant) + `next_anniversary_date` (solar date).
- **"now" cố định:** các case dùng mốc `now` ghi rõ offset. Khi chạy, tiêm clock cố định (usecase/repository nhận `now` hoặc `plan` closure), không dựa vào đồng hồ máy.
- **Môi trường:** Postgres 16 testcontainers; không cần GCS/HRM (không case ảnh, không case auth). Không dùng mock để assert plan: đọc thẳng bảng `memorials`/`users`.
- **Response API:** envelope `{"success":true,"data":…}`; lỗi `{"success":false,"error":{"code",…},"details":{"field"}}`.
- **Dữ liệu dòng cũ (AC17a):** phải seed thẳng SQL (`reminder_days_before=14`, `reminder_time='07:30'`) vì request ghi đã bị thu hẹp; không tạo được qua API.

## Nhóm P8 — Hợp đồng nhắc v4.0 (Phase 8)

### MEM-P8-01 · Tạo mục có nhắc hợp lệ → 201, plan ghi cùng transaction
- **AC:** 9, 34 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** user U chưa từng báo múi giờ (`users.timezone = 'Asia/Ho_Chi_Minh'`); clock cố định `2026-10-14T09:00:00+07:00`; sổ trống.
- **Bước:**
  1. `POST /v1/memorials` body `{"full_name":"Nguyễn Văn A","relationship":"FATHER","death_calendar":"lunar","death_day":15,"death_month":10,"reminder":{"days_before":1,"time":"07:00"}}`.
  2. Đọc `201`; đọc dòng vừa tạo trong DB.
- **Kỳ vọng:**
  - `201`, `data.reminder = {"days_before":1,"time":"07:00"}`, không có `next_reminder_at`/`next_anniversary_date`.
  - DB: `next_anniversary_date = 2026-11-23`, `next_reminder_at = 2026-11-22T00:00:00Z` (`07:00` giờ VN).
  - Không có dòng notification nào được tạo (xem gap G1 — hiện chưa có bảng để đếm).

### MEM-P8-02 · Tạo mục không nhắc (`null` và vắng mặt) → plan NULL
- **AC:** 8, 35 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** như P8-01.
- **Bước:** gửi hai request độc lập: (a) `"reminder": null`, (b) bỏ hẳn key `reminder`; mỗi request đọc DB.
- **Kỳ vọng:** cả hai `201`, `data.reminder = null`; DB `reminder_days_before IS NULL`, `reminder_time IS NULL`, `next_reminder_at IS NULL`, `next_anniversary_date IS NULL`. Hai request cho kết quả giống nhau.

### MEM-P8-03 · Toàn bộ 16 lựa chọn hợp lệ (0/1/3/7 × 06:00/07:00/12:00/19:00)
- **AC:** 9, 34 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** mỗi lượt một user/sổ trống; clock `2026-10-14T09:00:00+07:00`; cùng mục lunar 15/10 (kỳ giỗ 2026-11-23).
- **Bước:** với từng cặp trong bảng, `POST` mục có `reminder` tương ứng; đọc DB.
- **Kỳ vọng:** mọi cặp trả `201`, không `400`; `next_anniversary_date = 2026-11-23`; `next_reminder_at` đúng bảng (UTC):

| lead | 06:00 | 07:00 | 12:00 | 19:00 |
|---|---|---|---|---|
| 0 | 2026-11-22T23:00Z | 2026-11-23T00:00Z | 2026-11-23T05:00Z | 2026-11-23T12:00Z |
| 1 | 2026-11-21T23:00Z | 2026-11-22T00:00Z | 2026-11-22T05:00Z | 2026-11-22T12:00Z |
| 3 | 2026-11-19T23:00Z | 2026-11-20T00:00Z | 2026-11-20T05:00Z | 2026-11-20T12:00Z |
| 7 | 2026-11-15T23:00Z | 2026-11-16T00:00Z | 2026-11-16T05:00Z | 2026-11-16T12:00Z |

### MEM-P8-04 · `days_before` ngoài tập hợp khi ghi → 400, không tạo dòng
- **AC:** 9 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** user hợp lệ; sổ trống; body còn lại hợp lệ.
- **Bước:** `POST` lần lượt `days_before` = `2`, `14`, `31`, `-1`.
- **Kỳ vọng:** mỗi request `400 VALIDATION_ERROR`, `details.field = "reminder.days_before"`; `SELECT count(*)` không đổi (0 dòng). `14` là giá trị hợp lệ **khi đọc** dòng cũ nhưng phải bị từ chối **khi ghi** (AC17a).

### MEM-P8-05 · `time` ngoài tập hợp khi ghi → 400, không tạo dòng
- **AC:** 9 · **Loại:** API + DB · **Ưu tiên:** P0
- **Bước:** `POST` lần lượt `time` = `"07:30"`, `"7:00"`, `"24:00"`, `""`, `"06:60"`.
- **Kỳ vọng:** mỗi request `400 VALIDATION_ERROR`, `details.field = "reminder.time"`; không dòng nào được tạo. `"07:30"` hợp lệ khi đọc dòng cũ (AC17a) nhưng không ghi được.

### MEM-P8-06 · Thiếu field con bắt buộc trong `reminder` → 400
- **AC:** 9 + schema `MemorialReminderRequest` (required `days_before`, `time`) · **Loại:** API · **Ưu tiên:** P1
- **Bước:** `POST` (a) `"reminder":{"days_before":1}`, (b) `"reminder":{"time":"07:00"}`, (c) `"reminder":{}`.
- **Kỳ vọng:** cả ba `400 VALIDATION_ERROR`, không tạo dòng; `details.field` = `"reminder.time"` (a), `"reminder.days_before"` (b), một trong hai field (c).
- **Rủi ro thiết kế:** nếu DTO dùng `int` (không phải `*int`), `days_before` vắng mặt thành `0` và lọt qua validation. Contract ghi `required`; case này khoá đúng contract — xem A2.

### MEM-P8-07 · Field cũ `add_to_os_reminder` bị từ chối như field lạ
- **AC:** 12 · **Loại:** API + DB · **Ưu tiên:** P0
- **Bước:** `POST` body hợp lệ + `"add_to_os_reminder": true`.
- **Kỳ vọng:** `400 VALIDATION_ERROR`; không tạo dòng; `details.field` do decoder trả là `"add_to_os_reminder"` (tên key trần — xem A1).
- **Lặp lại cho `PUT`:** body hợp lệ + field này → `400`, dòng và plan không đổi.

### MEM-P8-08 · `reminder.timezone` (field cũ) bị từ chối
- **AC:** 12 · **Loại:** API + DB · **Ưu tiên:** P0
- **Bước:** `POST` với `"reminder":{"days_before":1,"time":"07:00","timezone":"Asia/Ho_Chi_Minh"}`; lặp lại bằng `PUT` trên mục có sẵn.
- **Kỳ vọng:** cả hai `400 VALIDATION_ERROR`; không tạo/không đổi dòng, plan giữ nguyên. `details.field` = `"timezone"` theo decoder hiện tại (không phải `reminder.timezone`) — xem A1.

### MEM-P8-09 · Sai kiểu JSON trong `reminder` → 400, không ghi
- **AC:** 12 · **Loại:** API · **Ưu tiên:** P1
- **Bước:** `POST` với (a) `"days_before":"2"` (string), (b) `"reminder":"on"` (string thay object).
- **Kỳ vọng:** `400 VALIDATION_ERROR`; không dòng nào được tạo. Không assert `details.field` (decoder trả tên field trần, spec chưa chốt — A1).

### MEM-P8-10 · `PUT` đổi nhắc hợp lệ → plan thay trong cùng transaction
- **AC:** 18, 34 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** tạo mục lunar 15/10, `reminder 1 / 07:00`, clock `2026-10-14T09:00+07`; plan ban đầu `2026-11-22T00:00Z`.
- **Bước:** `PUT /v1/memorials/{id}` với cùng ngày mất, `reminder 3 / 12:00`; đọc DB.
- **Kỳ vọng:** `200`; `data.reminder = {"days_before":3,"time":"12:00"}`; DB `next_reminder_at = 2026-11-20T05:00Z`, `next_anniversary_date = 2026-11-23`; plan cũ bị ghi đè, không còn giá trị cũ; `updated_at` mới hơn; `id`, `user_id`, `created_at`, `photo_url` không đổi.

### MEM-P8-11 · `PUT` bỏ `reminder` → tắt nhắc, plan NULL
- **AC:** 18, 35 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** mục có nhắc và plan khác NULL.
- **Bước:** `PUT` body đầy đủ nhưng không có key `reminder`.
- **Kỳ vọng:** `200`, `data.reminder = null`; DB `reminder_*`, `next_reminder_at`, `next_anniversary_date` đều NULL; các field khác đúng body mới.

### MEM-P8-12 · `PUT` gửi lại giá trị cũ 14/07:30 → 400, dòng và plan không đổi
- **AC:** 9, 17a, 20 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** seed dòng cũ có `reminder_days_before=14`, `reminder_time='07:30'`; chạy replan để dòng có plan hợp lệ (dùng P8-15).
- **Bước:** `PUT` body đầy đủ, giữ nguyên `reminder 14 / 07:30`.
- **Kỳ vọng:** `400 VALIDATION_ERROR`, `details.field = "reminder.days_before"` (hoặc `reminder.time` nếu đổi riêng); dòng, `updated_at` và plan cũ không đổi. Đây là hệ quả đã chốt: client phải chọn lại giá trị gần nhất khi sửa mục cũ (product FR-MEM-007).

### MEM-P8-13 · Đọc dòng cũ 14/07:30 → trả nguyên, không validate lại
- **AC:** 17a · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** seed SQL dòng có `reminder_days_before=14`, `reminder_time='07:30'`, `next_* = NULL`; `GET /v1/memorials` và `/v1/memorials/{id}`.
- **Bước:** đọc cả list và detail; sau đó đọc lại DB.
- **Kỳ vọng:** cả hai `200`; `data.reminder = {"days_before":14,"time":"07:30"}` đúng nguyên; **không** `400`, không chuẩn hoá về 7/07:00, không tự sửa DB hay plan (vẫn NULL nếu trước đó NULL). `time` trả `"07:30"` (không mất phút).

### MEM-P8-14 · Response không lộ plan và không còn field cũ
- **AC:** 17b · **Loại:** API · **Ưu tiên:** P0
- **Bước:** với `POST` (P8-01), `PUT` (P8-10), `GET` detail và `GET` list: kiểm key của `data` (và từng item).
- **Kỳ vọng:** không tồn tại `next_reminder_at`, `next_anniversary_date` ở bất kỳ cấp nào; không có `add_to_os_reminder`; `reminder` chỉ có đúng hai key `days_before`, `time`; `reminder` có `timezone` → fail case.

### MEM-P8-15 · Dòng cũ vẫn được lập kế hoạch theo 14/07:30
- **AC:** 17a, 34 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** dòng seed như P8-13 (lunar 15/10, plan NULL); clock `2026-10-14T09:00+07`.
- **Bước:** gọi `ReplanUser` (hoặc `PlanUnplanned` nếu đã có — Phase 10) cho user; đọc DB.
- **Kỳ vọng:** plan được ghi, không bị từ chối: `next_anniversary_date = 2026-11-23`, `next_reminder_at = 2026-11-09T00:30:00Z` (14 ngày trước, `07:30` giờ VN). Job tương lai dùng đúng giá trị này (AC17a).

## Nhóm P9 — Lập kế hoạch nhắc (Phase 9)

### MEM-P9-01 · Mặc định múi giờ VN khi tài khoản chưa từng báo
- **AC:** 34, 38 · **Loại:** DB + E2E · **Ưu tiên:** P0
- **Tiền đề:** user mới, không `PATCH timezone`; DB `users.timezone = 'Asia/Ho_Chi_Minh'`; clock `2026-10-14T09:00+07`.
- **Bước:** tạo mục lunar 15/10, `reminder 1 / 07:00`; đọc DB và `SELECT timezone FROM users`.
- **Kỳ vọng:** `next_reminder_at = 2026-11-22T00:00Z` (07:00 VN), `next_anniversary_date = 2026-11-23`; `users.timezone` vẫn là giá trị mặc định.

### MEM-P9-02 · Plan lỗi khi tạo → rollback toàn bộ, 500, không có dòng
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P0
- **Tiền đề:** repository test; `PlanFunc` được tiêm và trả lỗi.
- **Bước:** gọi `Create(ctx, m, max, plan)` với closure trả `errors.New("plan failed")`.
- **Kỳ vọng:** trả lỗi; `SELECT count(*) FROM memorials WHERE user_id=U` = 0; không có dòng mồ côi, không có plan. Handler map thành `500 INTERNAL_ERROR` (không lộ chi tiết).

### MEM-P9-03 · Plan lỗi khi sửa → rollback, dòng + plan cũ giữ nguyên
- **AC:** 20, 34 · **Loại:** DB · **Ưu tiên:** P0
- **Tiền đề:** mục có plan cũ `2026-11-22T00:00Z`; `PlanFunc` lỗi.
- **Bước:** gọi `Update` với `full_name` mới + reminder mới + closure lỗi.
- **Kỳ vọng:** lỗi; DB giữ nguyên **toàn bộ** dòng: `full_name` cũ, `reminder_*` cũ, `next_*` cũ, `updated_at` cũ. Không có ghi một phần.

### MEM-P9-04 · Xoá mục → không còn dòng/plan, lượt job sau không thấy
- **AC:** 22, 24, 36 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** mục có plan đến hạn (`next_reminder_at <= now`).
- **Bước:** `DELETE /v1/memorials/{id}`; đọc DB; chạy lại `DELETE` lần hai; chạy query mà job sẽ dùng (`SELECT … WHERE next_reminder_at <= now()`).
- **Kỳ vọng:** lần đầu `200`; `SELECT` theo id không còn dòng; query due không trả mục đó (AC36); lần hai `404 MEMORIAL_NOT_FOUND` và không xoá gì thêm.
- **Gap:** phần xoá lời nhắc memorial khỏi inbox trong cùng transaction chưa kiểm được (G1).

### MEM-P9-05 · Response xoá đúng envelope, không có `data`
- **AC:** 22 · **Loại:** API · **Ưu tiên:** P1
- **Bước:** `DELETE` mục hợp lệ; đọc raw JSON.
- **Kỳ vọng:** `200`, body đúng `{"success":true}` — không có key `data`, không có item.

### MEM-P9-06 · Dòng có nhắc nhưng plan NULL được lập kế hoạch khi replan
- **AC:** 39 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** seed dòng có `reminder_*` nhưng `next_* = NULL` (mô phỏng sau migration 0041); clock cố định.
- **Bước:** `ReplanUser(userID)`; đọc DB.
- **Kỳ vọng:** plan được ghi theo đúng rule AC34, `next_reminder_at >= now`, `next_anniversary_date` là kỳ giỗ tương ứng; không gửi/không tạo notification.
- **Gap:** nhánh "đầu lượt job kế tiếp" (`PlanUnplanned`, AC39/AC40) thuộc Phase 10; case này chỉ chứng minh rule qua `ReplanUser`. Xem G3.

### MEM-P9-07 · `ReplanUser` chỉ đụng mục có nhắc; mục không nhắc giữ NULL
- **AC:** 35, 37 · **Loại:** DB · **Ưu tiên:** P0
- **Tiền đề:** user có 3 mục: (a) có nhắc + plan cũ, (b) không nhắc + NULL, (c) có nhắc + plan cũ; đổi `users.timezone` sang `America/Los_Angeles`.
- **Bước:** `ReplanUser`; đọc cả 3 dòng.
- **Kỳ vọng:** (a) và (c) được tính lại theo LA; (b) vẫn `reminder_* NULL`, `next_* NULL`, không bị thêm plan, không lỗi.

### MEM-P9-08 · Một dòng plan lỗi → rollback cả lô replan
- **AC:** 35, 37 · **Loại:** DB · **Ưu tiên:** P0
- **Tiền đề:** 3 mục có nhắc; `PlanFunc` trả lỗi ở dòng thứ 2.
- **Bước:** `ReplanUser`; đọc plan cả 3 dòng.
- **Kỳ vọng:** trả lỗi; **không** dòng nào bị đổi plan (cả 3 giữ plan cũ), dù dòng 1 đã tính xong — một transaction. `users.timezone` (do profile ghi trước đó) vẫn giữ giá trị mới; profile map thành `500 INTERNAL_ERROR`.

### MEM-P9-09 · Thời điểm nhắc đã qua trong năm → tính kỳ kế
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P0
- **Tiền đề:** clock `2026-11-22T20:00:00+07:00`; mục lunar 15/10, `reminder 1 / 07:00` (vector `reminder-moment` case 6).
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** `next_anniversary_date = 2027-11-12`, `next_reminder_at = 2027-11-11T00:00Z` (07:00 VN); **không** giữ 2026-11-23 hay 2026-11-22.

### MEM-P9-10 · Thời điểm nhắc đúng bằng `now` → vẫn tính kỳ này
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2026-11-22T07:00:00+07:00`; mục lunar 15/10, `reminder 1 / 07:00`.
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** giữ `2026-11-23` / `2026-11-22T00:00Z` (điều kiện là "không trước `now`", `>=` không phải `>`). Nếu code dùng `>`, case fail.

### MEM-P9-11 · Kỳ giỗ hôm nay, giờ nhắc trong ngày đã qua → kỳ sau
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2026-11-23T08:00:00+07:00`; mục lunar 15/10, `reminder 0 / 06:00` (vector case 7).
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** `2027-11-12` / `2027-11-11T23:00Z` (06:00 VN ngày 12/11/2027).

### MEM-P9-12 · Kỳ giỗ hôm nay, giờ nhắc trong ngày chưa tới → hôm nay
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2026-11-23T05:00:00+07:00`; mục lunar 15/10, `reminder 0 / 06:00`.
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** `2026-11-23` / `2026-11-22T23:00Z`.

### MEM-P9-13 · Tài khoản Los Angeles, 07:00 giờ địa phương
- **AC:** 34, 37 · **Loại:** DB · **Ưu tiên:** P0
- **Tiền đề:** `users.timezone='America/Los_Angeles'`; clock `2026-10-14T09:00:00-07:00`; mục lunar 15/10, `reminder 1 / 07:00`.
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** `next_anniversary_date = 2026-11-23`; `next_reminder_at = 2026-11-22T15:00:00Z` (= 07:00 PST, offset đã đổi từ PDT sang PST sau 01/11/2026). Không dùng 00:00Z (giờ VN).

### MEM-P9-14 · Los Angeles 19:00 → instant rơi sang ngày kế theo giờ VN
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** như P9-13 nhưng `reminder 1 / 19:00`.
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** `next_anniversary_date = 2026-11-23`; `next_reminder_at = 2026-11-23T03:00:00Z` (22/11 19:00 PST). Theo giờ VN instant này là 23/11 10:00 — **cùng ngày dân sự với kỳ giỗ**, nên implementation dùng "hôm nay" theo VN sẽ tính sai; case này khoá việc dùng múi giờ tài khoản.

### MEM-P9-15 · Biên nửa đêm theo múi giờ tài khoản (Los Angeles)
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** `America/Los_Angeles`; mục lunar 15/10, `reminder 0 / 06:00`.
- **Bước:** tạo hai mục/user riêng với clock (a) `2026-11-23T00:00:00-08:00`, (b) `2026-11-24T00:00:00-08:00`; đọc DB.
- **Kỳ vọng:**
  - (a) kỳ giỗ `2026-11-23`, plan `2026-11-23T14:00Z` (06:00 PST).
  - (b) kỳ giỗ đã hết theo LA → `2027-11-12`, plan `2027-11-12T14:00Z` (06:00 PST).
  - Không dùng ngày theo VN để quyết định "hôm nay".

### MEM-P9-16 · DST mùa xuân (Los Angeles 14/03/2027)
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P2
- **Tiền đề:** `America/Los_Angeles`; clock `2027-01-01T00:00:00-08:00`; mục solar `2024-03-14`.
- **Bước:** tạo hai mục: (a) `reminder 1 / 07:00`, (b) `reminder 0 / 07:00`.
- **Kỳ vọng:** kỳ giỗ `2027-03-14`; (a) `2027-03-13T15:00Z` (07:00 PST, -08:00), (b) `2027-03-14T14:00Z` (07:00 PDT, -07:00). Giờ tường vẫn là 07:00; nếu code trừ 24h tuyệt đối từ (b) sẽ ra 06:00 giờ địa phương → fail.

### MEM-P9-17 · DST mùa thu (Los Angeles 07/11/2027)
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P2
- **Tiền đề:** `America/Los_Angeles`; clock `2027-09-01T00:00:00-07:00`; mục solar `2024-11-07`.
- **Bước:** tạo hai mục: (a) `reminder 1 / 07:00`, (b) `reminder 0 / 07:00`.
- **Kỳ vọng:** kỳ giỗ `2027-11-07`; (a) `2027-11-06T14:00Z` (07:00 PDT), (b) `2027-11-07T15:00Z` (07:00 PST). Tương tự, cộng 24h tuyệt đối sẽ lệch một giờ.

### MEM-P9-18 · Không biết năm + cờ tháng nhuận → kỳ giỗ ở tháng thường
- **AC:** 34 (BR-MEM-05) · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2025-06-01T00:00:00+07:00`; mục `death_date NULL`, `death_calendar lunar`, `death_day 10`, `death_month 6`, `death_leap_month true`; `reminder 1 / 07:00`.
- **Bước:** tạo mục; đọc DB + response `GET`.
- **Kỳ vọng:** `next_anniversary_date = 2025-07-04` (tháng 6 thường, không phải 03/08/2025 là tháng nhuận); plan `2025-07-03T00:00Z`. `GET` vẫn trả `death_leap_month: true` (cờ lưu nguyên, chỉ không đổi kỳ giỗ).

### MEM-P9-19 · Ngày 30 trong tháng âm 29 ngày → ngày 29
- **AC:** 34 (BR-MEM-06) · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2026-08-01T00:00:00+07:00`; mục lunar `death_day 30`, `death_month 7`, không năm; `reminder 3 / 12:00`.
- **Bước:** tạo mục; đọc DB.
- **Kỳ vọng:** `next_anniversary_date = 2026-09-10` (29/7 âm); `next_reminder_at = 2026-09-07T05:00Z` (12:00 VN).

### MEM-P9-20 · 29/02 rơi vào năm thường và năm nhuận
- **AC:** 34 (BR-MEM-07) · **Loại:** DB · **Ưu tiên:** P2
- **Tiền đề:** mục solar `death_date = 2024-02-29`, `reminder 0 / 06:00`.
- **Bước:** (a) clock `2026-01-10T00:00:00+07:00`; (b) clock `2027-12-01T00:00:00+07:00`; mỗi lượt tạo mục và đọc DB.
- **Kỳ vọng:** (a) kỳ giỗ `2026-02-28`, plan `2026-02-27T23:00Z`; (b) kỳ giỗ `2028-02-29`, plan `2028-02-28T23:00Z` (06:00 VN ngày 29/02/2028).

### MEM-P9-21 · Tạo mục chờ khoá `users` và dùng múi giờ vừa commit
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P2 (timing-sensitive)
- **Tiền đề:** user VN; clock cố định `2026-10-14T09:00+07`; mục lunar 15/10, `reminder 1 / 07:00`.
- **Bước:**
  1. Tx A: `BEGIN; UPDATE users SET timezone='America/Los_Angeles' WHERE id=U;` (chưa commit).
  2. Goroutine B: `Create` mục trong tx riêng → phải chờ `SELECT … FOR UPDATE` trên `users`.
  3. Chờ 200 ms, xác nhận B chưa trả (còn block).
  4. Commit A; B chạy tiếp.
- **Kỳ vọng:** B chỉ commit sau A; plan dùng LA: `2026-11-22T15:00Z`. Nếu B trả trước khi A commit hoặc plan dùng VN → fail. Test phải có timeout và ghi rõ đây là kiểm tra thứ tự, không phải benchmark.

### MEM-P9-22 · `users.timezone` hỏng trong DB → create/update 500, không ghi
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P2
- **Tiền đề:** seed SQL `UPDATE users SET timezone='Not/AZone'` (cột cho phép); mục cũ có plan.
- **Bước:** (a) `POST` mục có nhắc; (b) `PUT` mục cũ đổi tên + nhắc.
- **Kỳ vọng:** cả hai `500 INTERNAL_ERROR`; (a) không tạo dòng; (b) dòng + plan cũ không đổi. Không lộ chi tiết zone trong message.
- **Ghi chú:** đây là dữ liệu ngoài luồng (DB bị sửa tay), không phải đường người dùng; case bảo vệ fail-fast của `time.LoadLocation`.

### MEM-P9-23 · `PUT` đổi ngày giỗ → plan tính từ kỳ mới, không từ plan cũ
- **AC:** 34 · **Loại:** API + DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2026-10-14T09:00+07`; mục solar `death_date 2020-11-20`, `reminder 1 / 07:00` → plan `2026-11-19T00:00Z`, kỳ giỗ `2026-11-20`.
- **Bước:** `PUT` đổi `death_date` thành `2020-12-20`, giữ `reminder 1 / 07:00`; đọc DB.
- **Kỳ vọng:** kỳ giỗ `2026-12-20`, plan `2026-12-19T00:00Z`; không giữ `2026-11-19`.

### MEM-P9-24 · `PUT` đổi sang mốc nhắc đã qua trong ngày giỗ → kỳ sau
- **AC:** 34 · **Loại:** API + DB · **Ưu tiên:** P1
- **Tiền đề:** clock `2026-11-23T08:00:00+07:00`; mục lunar 15/10 đang có `reminder 7 / 19:00` (mốc 16/11 đã qua, plan đã là kỳ 2027).
- **Bước:** `PUT` cùng ngày mất, đổi `reminder 0 / 06:00` (mốc hôm nay 06:00 đã qua); đọc DB.
- **Kỳ vọng:** `200`; `next_anniversary_date = 2027-11-12`, `next_reminder_at = 2027-11-11T23:00Z` (06:00 VN ngày 12/11/2027); không giữ kỳ 2026-11-23, không gửi bù cho kỳ đã qua.

## Nhóm VEC — Vector sản phẩm (Phase 7 + AC46)

> Điều kiện chung: test đọc file từ **gốc repo** (`docs/product/memorial/rules/…`), không chép giá trị vào code. Thiếu file → test **fail**, không `t.Skip`. So sánh instant, không so chuỗi offset.

### MEM-VEC-01 · `death-date-conversion.json` — 9 case
- **AC:** 46 (Phase 7) · **Loại:** UNIT · **Ưu tiên:** P0
- **Bước:** chạy `SolarToLunar`/`LunarToSolar` cho mọi case trong file.
- **Kỳ vọng:** 9/9 khớp `expected`; các case `valid:false` (10/6 nhuận/2026; 30/7/2026) trả invalid, không panic.

### MEM-VEC-02 · `next-anniversary.json` — 17 case
- **AC:** 46 · **Loại:** UNIT · **Ưu tiên:** P0
- **Bước:** với mỗi case, gọi `NextAnniversary(key, today)`.
- **Kỳ vọng:** 17/17 khớp `expected.next_date`. Chỉ so `next_date`; `days_left`/`ordinal` là việc client (design §"Product vectors"). Bao gồm: tháng nhuận, ngày 30 tháng thiếu, 29/02, kỳ đã qua, kỳ hôm nay.

### MEM-VEC-03 · `reminder-moment.json` — 7 case
- **AC:** 46 · **Loại:** UNIT · **Ưu tiên:** P0
- **Bước:** `PlanReminder(…, notBefore = today)` với `now`/`time_zone`/`lead_days`/`time` từng case.
- **Kỳ vọng:** 7/7 khớp `anniversary_date` và `reminder_at` (so instant). Bao gồm LA (-08:00), moment đã qua, kỳ giỗ hôm nay.

### MEM-VEC-04 · `reminder-moment.json` — `delivery_cases` 3 case + biên nửa đêm
- **AC:** 46 · **Loại:** UNIT · **Ưu tiên:** P0
- **Bước:** `ShouldDeliver(plan, loc, now)` cho 3 case trong file; thêm hai biên ngoài file: `2026-11-23T23:59:59-08:00` (LA) và `2026-11-24T00:00:00-08:00` (LA) với kỳ giỗ `2026-11-23`.
- **Kỳ vọng:** 3/3 khớp `deliver` (gửi trễ trong ngày = true; sau khi ngày kết thúc = false; đúng giờ = true). Biên: `true` ở 23:59:59, `false` ở 00:00:00 — nửa đêm theo múi giờ tài khoản, không theo UTC.

## Traceability — AC → case

| AC | Case bao phủ | Kết quả | Evidence |
|---|---|---|---|
| 9 | P8-03, P8-04, P8-05, P8-06, P8-12 | **PASS** | `TestMemorialUsecase_Create_EveryReminderChoiceIsAccepted`, `TestMemorialUsecase_Create_Validation`, `TestQA_AllReminderChoicesPlanExact`, `TestQA_LegacyLeadIsRejectedOnWrite`, `TestQA_ReminderTimeEdgeValuesAreRejected`, E2E `AC3-AC12` |
| 12 | P8-07, P8-08, P8-09 | **PASS** | E2E `AC3-AC12` (field `add_to_os_reminder`, `timezone`), `TestMemorialHandler_Create_BadBodies`, `TestQA_ReminderWrongTypesAre400` |
| 17a | P8-12, P8-13, P8-15 | **PASS** | `TestMemorialRepository_ReadsLegacyReminder`, `TestPlanReminder_LegacySettingsKeepsWorking`, `TestQA_LegacyReminderReadAndNoPlanOnTheWire`, `TestQA_LegacyValuesAreRejectedOnUpdate`, `TestQA_ReplanLegacyRowWithTheRealPlanner` |
| 17b | P8-14 | **PASS** | `TestMemorialHandler_Create_Success`, `TestQA_LegacyReminderReadAndNoPlanOnTheWire` |
| 22 | P9-04, P9-05 | **PASS (dữ liệu) / NOT RUN (inbox)** | E2E `AC1/…/AC22` (delete, 404 lần hai, không `data`), `TestMemorialRepository_Delete`; phần inbox G1 |
| 34 | P8-01, P8-10, P9-01…P9-24 | **PASS (plan) / NOT RUN (notification clause)** | `TestMemorialRepository_Create_WritesPlanInTx`, `TestQA_Update_PlanErrorRollsBackEverything`, vector `TestReminderMomentVectors`, `TestQA_*` (LA/DST/midnight/kỳ đã qua), E2E `AC1/…`; clause G1 |
| 35 | P8-02, P8-11, P9-07 | **PASS** | `TestMemorialRepository_CreateAndFind_PartialDate`, `TestMemorialRepository_Update_ClearsPlanWhenReminderRemoved`, `TestMemorialUsecase_Create_NoReminderHasNoPlan`, E2E `AC1/…` |
| 36 | P9-04 | **PASS** | E2E `AC1/…/AC22`; `TestMemorialRepository_Delete` |
| 37 | P9-07, P9-08 + profile PRO-10…PRO-14, PRO-21 | **PASS (cross-file)** | `TestMemorialRepository_ReplanUser`, `TestQA_Update_PlanErrorRollsBackEverything`, `TestProfileUsecase_Update_TimezoneReplansAfterTheWrite`, E2E `TestProfileFlow_E2E/AC32-AC36` |
| 38 | P9-01 | **PASS** | `TestMemorialRepository_Create_DefaultsToVietnamZone`, E2E `AC1/…` |
| 39 | P9-06 | **PASS (rule) / NOT RUN (job path)** | `TestQA_ReplanUser_PlansAnUnplannedLegacyRow`; `PlanUnplanned` Phase 10 (G3) |
| 46 | VEC-01…VEC-04 | **PASS** | `TestDeathDateConversionVectors`, `TestNextAnniversaryVectors`, `TestReminderMomentVectors`, `TestQA_DeliveryLAMidnightBoundary` |
| 18, 20, 24 | P8-10, P8-11, P8-12, P9-03, P9-04 | **PASS** | `TestMemorialRepository_Update`, E2E `AC1/…`, `TestQA_Update_PlanErrorRollsBackEverything` |

### Kết quả từng case

| Case | Kết quả | Evidence (test đã chạy) |
|---|---|---|
| P8-01 | PASS | `TestMemorialHandler_Create_Success`, `TestMemorialRepository_Create_WritesPlanInTx`, E2E `AC1/…` |
| P8-02 | PASS | `TestMemorialRepository_CreateAndFind_PartialDate`, `TestMemorialUsecase_Create_NoReminderHasNoPlan`, `TestQA_CreateReminderNullMeansOff`, E2E `AC1/…` |
| P8-03 | PASS | `TestQA_AllReminderChoicesPlanExact` (16/16 instant), `TestMemorialUsecase_Create_EveryReminderChoiceIsAccepted` |
| P8-04 | PASS | `TestMemorialUsecase_Create_Validation` (2/31/-1), `TestQA_LegacyLeadIsRejectedOnWrite` (14) |
| P8-05 | PASS | `TestMemorialUsecase_Create_Validation` (24:00, 07:30), `TestQA_ReminderTimeEdgeValuesAreRejected` (7:00, 06:60) |
| P8-06 | PASS | `TestMemorialUsecase_Create_Validation` (thiếu `days_before`, thiếu `time`) |
| P8-07 | PASS | E2E `AC3-AC12`: `add_to_os_reminder` → 400 field `add_to_os_reminder`; `TestMemorialHandler_Create_BadBodies` |
| P8-08 | PASS | E2E `AC3-AC12`: `reminder.timezone` → 400 field `timezone`; handler bad body |
| P8-09 | PASS | `TestQA_ReminderWrongTypesAre400` (string, object thay string, field con lạ) |
| P8-10 | PASS | E2E `AC1/…`: PUT 7/19, plan DB đúng giờ/ngày, id giữ; `TestMemorialRepository_Update` |
| P8-11 | PASS | E2E `AC1/…`: PUT bỏ reminder → DB NULL; `TestMemorialRepository_Update_ClearsPlanWhenReminderRemoved` |
| P8-12 | PASS | `TestQA_LegacyValuesAreRejectedOnUpdate` (14/07:30 → 400, repo không gọi) |
| P8-13 | PASS | `TestMemorialRepository_ReadsLegacyReminder`, `TestQA_LegacyReminderReadAndNoPlanOnTheWire` |
| P8-14 | PASS | `TestMemorialHandler_Create_Success`, `TestQA_LegacyReminderReadAndNoPlanOnTheWire` (GET/LIST) |
| P8-15 | PASS | `TestPlanReminder_LegacySettingsKeepsWorking`, `TestQA_ReplanLegacyRowWithTheRealPlanner` (14/07:30 → 09/11 15:30Z) |
| P9-01 | PASS | `TestMemorialRepository_Create_DefaultsToVietnamZone`, E2E plan DB |
| P9-02 | PASS | `TestMemorialRepository_Create_PlanErrorRollsBack` |
| P9-03 | PASS | `TestQA_Update_PlanErrorRollsBackEverything` (dòng, plan, `updated_at` cũ) |
| P9-04 | PASS | E2E `AC1/…/AC22` (delete, 404 lần hai), `TestMemorialRepository_Delete` |
| P9-05 | PASS | E2E `AC1/…/AC22` (`data` rỗng), `TestMemorialHandler_Delete` |
| P9-06 | PASS | `TestQA_ReplanUser_PlansAnUnplannedLegacyRow` |
| P9-07 | PASS | `TestMemorialRepository_ReplanUser` (3 mục + user khác) |
| P9-08 | PASS | `TestMemorialRepository_ReplanUser` (plan lỗi → rollback cả lô) |
| P9-09 | PASS | `TestReminderMomentVectors` case 6 |
| P9-10 | PASS | `TestQA_NowEqualToMomentLunar` (đúng dữ liệu lunar 15/10, `now` = mốc) |
| P9-11 | PASS | `TestReminderMomentVectors` case 7 |
| P9-12 | PASS | `TestQA_AnniversaryTodayBeforeMoment` |
| P9-13 | PASS | `TestReminderMomentVectors` case 5 (LA 07:00 → 15:00Z) |
| P9-14 | PASS | `TestQA_LAEveningCrossesTheVietnamDate` (03:00Z) |
| P9-15 | PASS | `TestQA_LAMidnightBoundary` (23/11 00:00 vs 24/11 00:00 LA) |
| P9-16 | PASS | `TestQA_LADSTSpringForward` |
| P9-17 | PASS | `TestQA_LADSTFallBack` |
| P9-18 | PASS | `TestQA_UnknownYearLeapFlagIsIgnoredForTheAnniversary` |
| P9-19 | PASS | `TestNextAnniversaryVectors` case 3 |
| P9-20 | PASS | `TestNextAnniversaryVectors` cases 15/16 |
| P9-21 | PASS | `TestQA_CreateWaitsForTheUsersLock` (B chờ A commit, plan LA) |
| P9-22 | PASS | `TestQA_CorruptAccountZoneFailsClosed` (create/update 500, không ghi) |
| P9-23 | PASS | E2E `AC1/…`: PUT đổi ngày 4/3, plan tính từ ngày mới |
| P9-24 | PASS | `TestQA_UpdateAfterTodaysMomentSkipsToNextYear` (planner; PUT path phủ bởi P8-10/P9-23) |
| VEC-01 | PASS | `TestDeathDateConversionVectors` (9/9) |
| VEC-02 | PASS | `TestNextAnniversaryVectors` (17/17) |
| VEC-03 | PASS | `TestReminderMomentVectors` (7/7) |
| VEC-04 | PASS | `TestReminderMomentVectors` delivery (3/3) + `TestQA_DeliveryLAMidnightBoundary` |

## Chưa phủ được ở môi trường hiện tại

| # | Mục | Lý do | Trạng thái |
|---|---|---|---|
| G1 | AC34 "không tạo notification trong request", AC22 "xoá lời nhắc khỏi inbox cùng transaction" | Feature notification (ADR-0001) chưa có spec/bảng inbox; Phase 10 bị chặn | **NOT RUN** — bổ sung case khi schema notification có |
| G2 | AC40–AC45 (job gửi nhắc) | Ngoài scope Phase 7–9 theo brief | **NOT RUN** — chờ Phase 10 |
| G3 | AC39 nhánh "đầu lượt job kế tiếp" (`PlanUnplanned`) | Task `PlanUnplanned` nằm ở Phase 10 | **NOT RUN**; rule đã PASS qua `ReplanUser` (P9-06) |
| G4 | Xoá mục khi job đang giữ khoá dòng | Cần job Phase 10 | **NOT RUN** — hoãn |

> G5 (test chờ khoá `users`) đã chạy được: `TestQA_CreateWaitsForTheUsersLock` PASS, không cần chuyển sang `pg_locks`.

## Câu hỏi / điểm chưa chốt

| # | Điểm | Kết luận sau verify |
|---|---|---|
| A1 | `details.field` cho field lạ | Đã chốt theo decoder: `add_to_os_reminder` và `timezone` (tên key trần); E2E assert đúng. Không cần đổi case |
| A2 | `reminder` thiếu `days_before` | Đã chốt: DTO dùng `*int`; thiếu → 400 `reminder.days_before` (test PASS) |
| A3 | IANA phân biệt hoa/thường | Code ghi chú cố ý case-sensitive (Linux); spec `profile` nên ghi rõ nếu muốn hợp đồng hoá — không phải bug |
| A4 | Thứ tự deploy Phase 9 trước Phase 10 | **Vẫn mở**: dòng cũ `next_* NULL` chỉ được lập khi user PATCH `timezone` hoặc job chạy; cần Tech Lead xác nhận backfill/PlanUnplanned sớm |

## Sign-off

| Vai trò | Tên | Kết quả | Ngày |
|---|---|---|---|
| QA (soạn + verify) | ✦ Thí Kiếm ✦ | **43/43 case PASS trong scope**; không bug feature; G1/G3 NOT RUN | 2026-12-09 |
| Dev backend (implement) | ✦ Luyện Khí ✦ | Code Phase 8–9 đã có (chưa commit) | 2026-12-09 |
| Tech Lead (duyệt A4) | ⚔ Đạo Sư ⚔ | Chờ | — |

> **Follow-up trước merge:** 25 test hàm `TestQA_*` đang chạy bằng overlay tạm (`/tmp/qa-overlay.json`), chưa nằm trong repo. Cần port vào test suite (domain/repository/handler) để evidence tái lập trong CI; không chặn verdict vì phần lớn case đã có test repo, nhưng các case LA/DST/midnight/lock hiện chỉ có overlay.

## Lần chạy

Ngày 2026-12-09 (Asia/Saigon). Worktree `feat/memorial-reminders`, code chưa commit trên HEAD `fe64576`.

| # | Lệnh | Kết quả | Ghi chú |
|---|---|---|---|
| 1 | `go build ./services/appService/... ./pkg/...` | exit 0 | build sạch |
| 2 | `go vet ./services/appService/...` | exit 0 | vet sạch |
| 3 | `go test ./services/appService/domain/... ./services/appService/usecase/... ./services/appService/delivery/http/...` | PASS — domain 0.595s, lunarcal 0.891s, usecase 8.742s, http 0.564s | toàn bộ unit/handler hiện có |
| 4 | `go test -count=1 ./services/appService/repository/` với Postgres scratch `127.0.0.1:55432` | **PASS — 35.561s** | chạy đủ package repository |
| 5 | `go test -count=1 -v ./services/appService/e2e/...` | **PASS — 151.173s, 0 FAIL** (38 PASS entry, 194 dòng `=== RUN` gồm subtest) | gồm `TestMemorialFlow_E2E` 3.73s và `TestProfileFlow_E2E` 6.23s |
| 6 | `go test -overlay=/tmp/qa-overlay.json -run TestQA_ ...` (overlay test tạm, không commit) | **PASS** — 10 domain, 6 usecase, 4 handler, 5 repository (25 test hàm) | phủ 16 lựa chọn, LA/DST/midnight, legacy replan, lock, corrupt zone, wrong-type JSON |

**Ghi chú môi trường:** lần chạy repository đầu tiên trên Postgres dùng chung `localhost:5432` gặp fail ngoài feature (`TestGalleryRepository_Upsert_IsAtomic`, `TestGenealogyMemberRepository_*`, panic `ClanHeadSwap`) và một duplicate email do dữ liệu/test khác chạm cùng DB; chạy lại trên Postgres scratch riêng thì **toàn bộ package PASS**. Không tính các fail đó là fail của memorial/profile.

**Bug feature:** không có. Không đánh FAIL nào trong scope.
