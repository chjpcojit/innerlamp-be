# Test cases — notification (inbox + push)

Version: 1.3
Last updated: 2026-12-09
Status: **Verified 2026-12-09 — 93 PASS / 0 FAIL / 3 NOT RUN trên 96 case.** Code notification + Phase 10 trong worktree; gate build/vet/gofmt/tidy xanh, repository Postgres PASS, E2E 42/42 PASS; **F-04 (AC52) đã sửa và chạy lại PASS** — `TestQA_Notification_DisabledPushLogsOnce` (log đúng một lần). 3 case NOT RUN: S-06 (OS permission), F-02 (ADC thật), F-07 (Firebase/APNs). Không case nào PASS mà không có test chạy.
Worktree: `/Users/chjpcoj/Documents/Programming/Go/workspaces/src/innerlamp-notification`, branch `feat/notification-inbox`, base `e9b69d2`. Không commit/push.
Nguồn: `requirements.md` v1.3 (57 AC + AC28b, Q-1…Q-3 chốt 2026-12-09), `design.md` v1.3, `tasks.md` v1.3, product `docs/product/notification/product.md` v1.1 + `rules/month-bucket.json`, contract `docs/specs/api/openapi.yaml` v4.2.0, ADR-0001/0002, memorial v4.6 Phase 10 (AC40–AC45).
Style tham chiếu: `docs/specs/features/memorial/test-cases.md`.

> **Đã chạy trên code cuối 2026-12-09** (không phải kế hoạch). Kết quả từng case, evidence và bug (đã đóng) ở §"Kết quả chạy"; case NOT RUN ghi rõ lý do. Mọi kỳ vọng bám AC/spec/contract; chỗ spec chưa chốt ghi ở §"Điểm đã chốt / còn mở".

## Phạm vi

| Trong phạm vi | Ngoài phạm vi |
|---|---|
| 57 AC của notification: list, unread/read state, settings, push token, producer write, dispatch, FCM driver, memorial Phase 10 integration | UI web/iOS/Android (copy, layout, badge) — thuộc spec platform |
| Contract v4.2.0: 8 operation, envelope, lỗi, header, rate limit, 409 `PUSH_TOKEN_CONFLICT` | Physical-device push thật (chỉ case manual F-07; chặn bởi A-1) |
| Migration `0042_notifications.sql`, transaction/idempotency/concurrency | Push queue/retry/dead-letter (TD-1, ngoài v1) |
| Bảo mật: 401/404/429, `no-store`, không lộ text/token, `user_id`/`sid` từ token | Retention/cleanup job (TD-2) |
| Month bucket 10 vector, gồm DST | Localization (TD-4) |

## Quy ước

- **ID:** `NTF-L-nn` (list), `NTF-R-nn` (read state), `NTF-S-nn` (settings), `NTF-T-nn` (push token), `NTF-P-nn` (producer), `NTF-D-nn` (dispatch), `NTF-F-nn` (FCM driver), `NTF-M-nn` (memorial Phase 10), `NTF-X-nn` (security/contract cross-cutting).
- **Loại:** `API` = handler/HTTP; `DB` = repository/SQL trên Postgres thật; `UNIT` = hàm thuần/usecase; `E2E` = binary thật + Postgres testcontainers; `MANUAL` = thiết bị thật/exploratory.
- **Ưu tiên:** `P0` = AC không thể pass nếu case fail; `P1` = hành vi chính, lỗi người dùng thấy; `P2` = biên/hiếm, không chặn phát hành một mình.
- **Tự động:** mọi case đều automatable, trừ `NTF-F-07` (manual/exploratory) và nhánh OS-permission của `NTF-S-06` (manual trên thiết bị).
- **Trạng thái:** `NOT RUN` = chưa chạy; chỉ ghi `PASS`/`FAIL` sau khi có code và chạy thật. Không suy PASS từ việc đọc spec.
- **Envelope:** thành công `{"success":true,"data":…}`; lỗi `{"success":false,"error":{"code","message","type"},"details":{…}}`.
- **"now" cố định:** `2026-12-09T04:05:00Z` (11:05 Asia/Saigon). Khi chạy, inject clock; không dựa đồng hồ máy. Các case biên tháng ghi `now` riêng.
- **Môi trường:** Postgres 16 testcontainers; Redis không cần; FCM thay bằng fake `Sender`/`httptest`; không cần HRM/GCS. Riêng F-07 cần Firebase project + APNs key (A-1).
- **"User A/B/C":** A = user 101, `Asia/Ho_Chi_Minh`, `push_notifications_enabled = true`; B = user 202, cùng TZ; C = user 303, `America/Los_Angeles`.
- **Session/token nền:** `s1` (A, active), `s2` (A, active), `s1r` (A, revoked), `s3` (B, active); `t1` iOS A-s1, `t2` Android A-s2, `tb` B-s3. Token thật trong test là chuỗi giả, không phải FCM token thật.
- **Notification nền:** N1 id 101 (A, Dec, unread, target memorial 7, `target_date=2026-12-12`), N2 id 102 (A, Dec, read), N3 id 103 (A, Nov, unread), N4 id 104 (A, Sep, unread), N5 id 201 (B, Dec, unread).

## Nhóm L — Danh sách thông báo (AC1–AC12)

### NTF-L-01 · Chỉ thông báo của tôi, mới → cũ, đủ field
- **AC:** 1, 7 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A sở hữu N1, N2, N3; B sở hữu N5; token A và B còn hiệu lực; `now` cố định.
- **Bước:**
  1. `GET /v1/notifications?limit=50` với token A.
  2. Lặp lại với token B.
- **Kỳ vọng:**
  - Cả hai `200`; A chỉ thấy N1, N2, N3; B chỉ thấy N5; không lẫn chéo.
  - Thứ tự `created_at DESC`, cùng mốc thì `id DESC`; N1 trước N2 trước N3.
  - Mỗi item có đúng `id, type, title, body, target, target_date, read_at, created_at`; không có `user_id`, `idempotency_key`, token/địa chỉ push.
  - `Cache-Control: no-store`.

### NTF-L-02 · Trang đầu là tháng mới nhất có dữ liệu, bỏ tháng trống
- **AC:** 2 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** `now = 2027-01-05T04:00:00Z`; A chỉ có 2 thông báo Dec 2026 và 1 thông báo Oct 2026; tháng 1/2027 trống.
- **Bước:** `GET /v1/notifications` không cursor.
- **Kỳ vọng:** `200`; `data.month = "2026-12"` (không phải `2027-01`); items chỉ của Dec; `has_more = true`; `next_cursor` khác null; không trả trang rỗng.

### NTF-L-03 · Hộp rỗng trả đúng shape, không null
- **AC:** 2 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A chưa có thông báo nào.
- **Bước:** `GET /v1/notifications`.
- **Kỳ vọng:** `200`; `data` là object; `data.items = []` (mảng rỗng, không `null`); `data.month = null`; `data.has_more = false`; `data.next_cursor = null`; `no-store`.

### NTF-L-04 · Tháng nhiều dòng: phân trang trong cùng tháng, không lặp
- **AC:** 3, 10 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 120 thông báo Dec 2026, id 1…120, `created_at` tăng dần; không có tháng cũ hơn; `limit=50`.
- **Bước:**
  1. Trang 1 không cursor.
  2. Trang 2 với `next_cursor` của trang 1.
  3. Trang 3 với `next_cursor` của trang 2.
- **Kỳ vọng:**
  - Trang 1: 50 item mới nhất (id 120…71), `month="2026-12"`, `has_more=true`, cursor khác null.
  - Trang 2: 50 item kế (70…21), `month` vẫn `"2026-12"`, không lặp item nào.
  - Trang 3: 20 item còn lại (20…1), `month="2026-12"`, `has_more=false`, `next_cursor=null`.
  - Hợp 3 trang = đúng 120 id, không thiếu/không lặp; thứ tự mới → cũ.

### NTF-L-05 · Hết tháng chuyển sang tháng cũ hơn gần nhất
- **AC:** 4 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 2 thông báo Dec và 3 thông báo Nov; không có tháng nào khác; `limit=2`.
- **Bước:** Trang 1; trang 2 với cursor; trang 3 với cursor của trang 2.
- **Kỳ vọng:** Trang 1: 2 item Dec, `month="2026-12"`, `has_more=true`; trang 2: 2 item Nov mới nhất, `month="2026-11"`, `has_more=true`; trang 3: 1 item Nov còn lại, `month="2026-11"`, `has_more=false`, `next_cursor=null`; không lặp Dec/Nov.

### NTF-L-06 · Bỏ qua tháng trống (Sep và Dec, không có Nov/Oct)
- **AC:** 4 · **Loại:** API + DB · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 1 thông báo Dec 2026 và 1 thông báo Sep 2026; không có Oct/Nov.
- **Bước:** Trang 1; trang 2 với cursor.
- **Kỳ vọng:** Trang 1 `month="2026-12"`; trang 2 nhảy thẳng `month="2026-09"`, có item Sep; không có trang `items: []` ở giữa; `has_more=false`.

### NTF-L-07 · Tháng vừa bị xoá rỗng: cursor nhảy sang tháng cũ, không trả trang rỗng
- **AC:** 4 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 2 thông báo Nov và 1 thông báo Oct; `limit=1`. Lấy cursor sau trang đầu (Nov).
- **Bước:**
  1. Xoá toàn bộ thông báo Nov (SQL, mô phỏng target bị xoá).
  2. Gửi lại cursor vừa lấy.
- **Kỳ vọng:** `200`; trả thẳng thông báo Oct; `month="2026-10"`; `items` không rỗng; `has_more=false`; không trả trang rỗng rồi mới sang Oct.

### NTF-L-08 · `limit` mặc định và cap
- **AC:** 5 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 150 thông báo trong Dec 2026; cấu hình dev `page_size=50`, `max_page_size=100`.
- **Bước:** Gọi lần lượt: không `limit`; `limit=500`; `limit=101`; `limit=100`; `limit=1`.
- **Kỳ vọng:** Không limit → 50 item; 500 → 100; 101 → 100; 100 → 100; 1 → 1. Không request nào trả 400; `month="2026-12"`; `has_more` đúng theo số còn lại.

### NTF-L-09 · `limit` không phải số nguyên dương → 400 `INVALID_LIMIT`
- **AC:** 5 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có thông báo; token hợp lệ.
- **Bước:** Gọi với `limit` lần lượt: `0`, `-1`, `1.5`, `abc`, rỗng (`limit=`).
- **Kỳ vọng:** Mỗi request `400`; `error.code="INVALID_LIMIT"`; `details.field="limit"`; không item nào; `no-store`.

### NTF-L-10 · Cursor hỏng, rỗng, quá dài
- **AC:** 6 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có dữ liệu; token hợp lệ.
- **Bước:**
  1. `cursor=not-a-cursor`.
  2. `cursor=` (chuỗi rỗng).
  3. Cursor dài 513 ký tự.
  4. Base64 JSON hợp lệ nhưng thiếu field/bản sai (`{"v":2}`).
- **Kỳ vọng:**
  - (1), (3), (4): `400 INVALID_CURSOR`, `details.field="cursor"`, không trả item, `no-store`.
  - (2): coi như không gửi cursor → `200` trang đầu tháng mới nhất; không 400.

### NTF-L-11 · Cursor lệch tháng / đổi múi giờ tài khoản
- **AC:** 6 · **Loại:** API + DB · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A có Dec + Nov; lấy `next_cursor` hợp lệ ở TZ VN.
- **Bước:**
  1. Giải mã cursor, sửa `month` sang tháng khác nhưng giữ `created_at`, gửi lại.
  2. Lấy cursor mới ở VN; `PATCH`/SQL đổi `users.timezone` sang `America/Los_Angeles`; gửi cursor cũ.
  3. Gọi lại không cursor sau khi đổi TZ.
- **Kỳ vọng:** (1) và (2) `400 INVALID_CURSOR`, `details.field="cursor"`, không trả dòng; (3) `200` trang đầu theo TZ mới, không lỗi.

### NTF-L-12 · Cùng `created_at`: keyset `(created_at,id)` không skip/repeat
- **AC:** 10 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 5 thông báo cùng `created_at=2026-12-01T03:00:00Z`, id 10…14; `limit=2`.
- **Bước:** Trang 1; trang 2; trang 3 với cursor tương ứng.
- **Kỳ vọng:** Trang 1 id `[14,13]`; trang 2 `[12,11]`; trang 3 `[10]`; hợp đủ 5 id, không lặp/không thiếu; trong cùng mốc luôn `id DESC`; cursor dùng `(created_at,id)`, không OFFSET.

### NTF-L-13 · Vector tháng + DST: 10/10 case `month-bucket.json`
- **AC:** 11 · **Loại:** UNIT + DB · **Ưu tiên:** P0 · **Tự động:** Có (unit + repository)
- **Tiền đề:** Test đọc thẳng `docs/product/notification/rules/month-bucket.json`, không copy dữ liệu vào code.
- **Bước:** Chạy hàm chia tháng cho 10 case; sau đó seed mỗi `created_at` vào DB và gọi list/unread để kiểm tra page month.
- **Kỳ vọng:** 10/10 khớp `expected.month`:

| # | `created_at` | TZ | Tháng |
|---|---|---|---|
| 1 | 2026-12-31T16:59:59Z | Asia/Ho_Chi_Minh | 2026-12 |
| 2 | 2026-12-31T17:00:00Z | Asia/Ho_Chi_Minh | 2027-01 |
| 3 | 2026-02-28T16:59:59Z | Asia/Ho_Chi_Minh | 2026-02 |
| 4 | 2026-02-28T17:00:00Z | Asia/Ho_Chi_Minh | 2026-03 |
| 5 | 2026-12-31T23:59:59Z | UTC | 2026-12 |
| 6 | 2027-01-01T00:00:00Z | UTC | 2027-01 |
| 7 | 2026-04-01T06:59:59Z | America/Los_Angeles | 2026-03 |
| 8 | 2026-04-01T07:00:00Z | America/Los_Angeles | 2026-04 |
| 9 | 2026-12-01T07:59:59Z | America/Los_Angeles | 2026-11 |
| 10 | 2026-12-01T08:00:00Z | America/Los_Angeles | 2026-12 |

- Case 7–10 phủ DST mùa xuân/thu; biên tính theo lịch địa phương rồi đổi UTC, không theo UTC.

### NTF-L-14 · Shape/nullability của item: `target`, `target_date`, `read_at`, `created_at`
- **AC:** 7 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có N1 (`target={type:"memorial",id:7}`, `target_date="2026-12-12"`, `read_at=null`) và N2 (`target=null`, `target_date=null`, `read_at="2026-12-08T04:00:00Z"`).
- **Bước:** `GET /v1/notifications`.
- **Kỳ vọng:**
  - `target` là object đúng hai key `type` (string), `id` (number) hoặc `null`, không có key lạ.
  - `target_date` đúng `YYYY-MM-DD` hoặc `null`.
  - `read_at` `null` hoặc RFC 3339 UTC kết thúc `Z`; `created_at` luôn RFC 3339 UTC `Z`.
  - Không có `user_id`, `idempotency_key`, token/push address, FCM id.

### NTF-L-15 · Không token / token hết hạn / refresh token → 401
- **AC:** 8 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có dữ liệu.
- **Bước:** Gọi list với: không header; access token hết hạn; refresh token; token sai chữ ký.
- **Kỳ vọng:** Mỗi request `401 UNAUTHORIZED`; không item; `no-store`; handler không chạy (unit dùng spy; e2e assert response/DB không đổi).

### NTF-L-16 · Vượt budget đọc 120/phút → 429, `Retry-After`
- **AC:** 12 · **Loại:** API · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A có dữ liệu; budget `read=120/phút`; B không bị ảnh hưởng.
- **Bước:** Gửi 120 request list trong 1 phút; request 121; sau đó B gọi list.
- **Kỳ vọng:** Request 121 `429 RATE_LIMITED`; có `Retry-After`; `details.retry_after_seconds > 0`; không item; `no-store`; handler không chạy; B vẫn `200`.

### NTF-L-17 · `no-store` trên cả response lỗi
- **AC:** 9 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có dữ liệu.
- **Bước:** Gọi list với: hợp lệ (200); `limit=0` (400); cursor hỏng (400); không token (401); vượt budget (429).
- **Kỳ vọng:** Mọi response có `Cache-Control: no-store`; không response lỗi nào thiếu header.

### NTF-L-18 · Bất biến `has_more`/`next_cursor`, biên đúng bội số `limit`
- **AC:** 3, 4 · **Loại:** API + DB · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 100 thông báo Dec (không tháng cũ); sau đó seed thêm 1 thành 101.
- **Bước:** Với 100: `limit=50` trang 1, 2. Với 101: `limit=50` trang 1, 2, 3.
- **Kỳ vọng:** `has_more=true` ⇒ `next_cursor` khác null; `has_more=false` ⇒ `next_cursor=null`; 100 → trang 2 đủ 50, `has_more=false`; 101 → trang 2 đủ 50, `has_more=true`, trang 3 có 1, `has_more=false`; không trang rỗng giữa chừng.

## Nhóm R — Unread count và read state (AC13–AC21)

### NTF-R-01 · Đếm chưa đọc trên mọi tháng và mọi loại
- **AC:** 13 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A: 2 unread Dec, 1 unread Nov, 1 read Sep; seed thêm 1 dòng `type="system"` unread (SQL, không qua `InsertTx`) để chứng minh không lọc type; B: 5 unread.
- **Bước:** `GET /v1/notifications/unread-count` với token A, rồi B.
- **Kỳ vọng:** A `200`, `data.unread_count=4` (gồm dòng system); B `200`, `5`; không lẫn; `no-store`.

### NTF-R-02 · Không có chưa đọc → `0`, không `null`
- **AC:** 14 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 3 thông báo đã đọc (hoặc 0 thông báo); B có 2 unread.
- **Bước:** Gọi unread-count cho A.
- **Kỳ vọng:** `200`; `data.unread_count` là number `0`, không `null`, không thiếu key; B vẫn `2`.

### NTF-R-03 · Đánh dấu một cái chưa đọc → `read_at` giờ server UTC
- **AC:** 15 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** N1 unread; clock inject `2026-12-09T04:05:00Z`; token A.
- **Bước:** `POST /v1/notifications/101/read`; đọc DB; gọi unread-count.
- **Kỳ vọng:** `200`; `data={id:101, read_at:"2026-12-09T04:05:00Z"}`; DB `read_at` đúng now; unread-count giảm 1; không dòng khác đổi; `no-store`.

### NTF-R-04 · Đánh dấu lại đã đọc → idempotent, giữ `read_at` cũ
- **AC:** 16 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** N1 đã đọc với `read_at=2026-12-08T04:00:00Z`; clock hiện tại muộn hơn.
- **Bước:** `POST /v1/notifications/101/read` hai lần.
- **Kỳ vọng:** Cả hai `200`; `read_at` vẫn `2026-12-08T04:00:00Z` (không ghi đè bằng now); DB không đổi; unread-count không đổi.

### NTF-R-05 · 404 đồng nhất: thiếu, của người khác, id không hợp lệ
- **AC:** 17 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** N5 thuộc B; A có N1 unread.
- **Bước:** Lần lượt `POST /v1/notifications/{id}/read` với `999999`, `201` (của B), `abc`, `0`, `-1`, `1.5`, `9223372036854775808`.
- **Kỳ vọng:** Mọi request `404 NOTIFICATION_NOT_FOUND`; body giống nhau (cùng code/message/type); không `read_at` nào đổi (N1 vẫn null, N5 vẫn null); `no-store`; không lộ id tồn tại.

### NTF-R-06 · "Đọc tất cả" phủ mọi tháng chưa tải (Q-3)
- **AC:** 18 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A: 2 unread Dec, 2 unread Nov, 1 read Sep; client mới tải trang Dec.
- **Bước:** `POST /v1/notifications/read-all`; đọc DB; gọi unread-count; gọi lại read-all.
- **Kỳ vọng:** Lần 1 `200`, `data.updated=4`; **tất cả** 4 unread (cả Nov) có `read_at=now`; Sep giữ nguyên; unread-count `0`; list vẫn trả đủ, không xoá. Lần 2 `200`, `updated=0`.

### NTF-R-07 · "Đọc tất cả" khi không còn chưa đọc → `updated: 0`
- **AC:** 18 · **Loại:** API · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A không có unread (hoặc hộp rỗng).
- **Bước:** `POST /v1/notifications/read-all`.
- **Kỳ vọng:** `200`; `data.updated=0`; không dòng nào đổi; idempotent.

### NTF-R-08 · Đọc không xoá/không ẩn; vẫn nằm đúng tháng
- **AC:** 19 · **Loại:** API + DB · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** N1 unread; đánh dấu đọc.
- **Bước:** `GET /v1/notifications` trang Dec; đọc DB.
- **Kỳ vọng:** N1 vẫn có trong items; `read_at` giữ nguyên; vẫn ở `month=2026-12`; unread-count không còn đếm; row tồn tại.

### NTF-R-09 · Mở list không tự đánh dấu (Q-1)
- **AC:** 20 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có 3 unread.
- **Bước:** Gọi list 3 lần (trang đầu và các trang); đọc DB; gọi unread-count.
- **Kỳ vọng:** Cả 3 lần `200`; unread-count vẫn `3`; cả 3 `read_at` vẫn `null`; không log read.

### NTF-R-10 · Read-state thiếu token → 401, không đổi gì
- **AC:** 21 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có N1 unread; token B hợp lệ.
- **Bước:** Gọi unread-count, mark-one, read-all với: không token, token hết hạn, refresh token.
- **Kỳ vọng:** Mỗi request `401 UNAUTHORIZED`; N1 vẫn unread; unread-count không đổi; `no-store`.

### NTF-R-11 · Vượt budget ghi 60/phút → 429, không đổi `read_at`
- **AC:** 21 · **Loại:** API · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A có N1 unread; budget `write=60/phút`.
- **Bước:** Gửi 60 request read-all (idempotent) hoặc mark-one; request 61.
- **Kỳ vọng:** Request 61 `429 RATE_LIMITED`; `Retry-After`; `details.retry_after_seconds > 0`; `read_at` không đổi bởi request bị chặn; `no-store`.

### NTF-R-12 · Budget đọc của unread-count độc lập budget ghi
- **AC:** 13, 21 · **Loại:** API · **Ưu tiên:** P2 · **Tự động:** Có (e2e)
- **Tiền đề:** A có N1 unread; read budget 120/phút; write budget 60/phút.
- **Bước:** Gửi 120 request unread-count; request 121; sau đó mark-one.
- **Kỳ vọng:** Request 121 `429`; mark-one vẫn `200` (budget khác); `read_at` chỉ đổi do mark-one.

### NTF-R-13 · Hai read-all song song: `updated` cộng đúng, không double count
- **AC:** 18 · **Loại:** DB · **Ưu tiên:** P2 · **Tự động:** Có (repository)
- **Tiền đề:** A có 50 unread; hai goroutine gọi read-all cùng lúc.
- **Bước:** Chạy song song; đọc `updated` từng request; đọc DB.
- **Kỳ vọng:** Cả hai `200`; tổng `updated=50`; toàn bộ 50 row có `read_at`; không row nào bị đếm hai lần; unread-count `0`.

## Nhóm S — Công tắc push của tài khoản (AC22–AC26)

### NTF-S-01 · Tài khoản mới mặc định `push_enabled=true`
- **AC:** 22 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A mới, chưa từng PATCH; cột `users.push_notifications_enabled` default true.
- **Bước:** `GET /v1/users/me/notification-settings` với token A.
- **Kỳ vọng:** `200`; `data.push_enabled=true`; DB true; `no-store`.

### NTF-S-02 · PATCH false/true, gửi lặp cùng giá trị
- **AC:** 23 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A đang true.
- **Bước:** PATCH `{"push_enabled":false}`; PATCH lại false; PATCH `{"push_enabled":true}`.
- **Kỳ vọng:** Mỗi lần `200` trả đúng giá trị đã lưu; DB chỉ một cột/giá trị; gửi lặp không lỗi, không tạo bản ghi mới; `no-store`.

### NTF-S-03 · Body settings sai → 400, không đổi giá trị
- **AC:** 24 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A đang true.
- **Bước:** PATCH lần lượt: `{}`, `{"unknown":true}`, `{"push_enabled":"true"}`, `{"push_enabled":1}`, `{"push_enabled":null}`, body rỗng, JSON hỏng, `{"push_enabled":true,"unknown":1}`.
- **Kỳ vọng:** Mỗi request `400 VALIDATION_ERROR`; `details.field="push_enabled"` theo AC24; giá trị lưu vẫn `true`; `no-store`.
- **Ghi chú:** với key lạ, decoder có thể trả tên key lạ; xem Q-A1.

### NTF-S-04 · Tắt push: không gửi, inbox/list/count/read state không đổi
- **AC:** 25 · **Loại:** API + DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** A `push_enabled=false`; t1/t2 active; seed notification N1 qua `InsertTx` + commit; fake sender đếm message.
- **Bước:** Gọi `Dispatch(N1)`; đọc DB; gọi list và unread-count.
- **Kỳ vọng:** Sender nhận `0` message; `Dispatch` trả nil, kết quả `skipped_account_switch`; N1 vẫn trong inbox; list có N1; unread-count tăng 1; `read_at` không đổi.

### NTF-S-05 · Bật lại: push tiếp tục tới token còn active, không cần đăng ký lại
- **AC:** 25 · **Loại:** API + DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** A `push_enabled=false`; t1/t2 active; N1 đã commit (không push); đổi sang true.
- **Bước:** PATCH true; seed N2 + commit; `Dispatch(N2)`.
- **Kỳ vọng:** Sender nhận 2 message (t1, t2); token rows vẫn còn, không cần PUT lại; N1 cũ **không** được push bù; N2 trong inbox.

### NTF-S-06 · Một công tắc cho tài khoản, không phải từng thiết bị; không đọc/ghi quyền OS
- **AC:** 26 · **Loại:** API + DB + MANUAL · **Ưu tiên:** P1 · **Tự động:** Một phần (API/DB); nhánh OS manual
- **Tiền đề:** A có 2 thiết bị/token t1, t2; cả hai OS permission đang allow.
- **Bước:**
  1. PATCH false từ thiết bị 1; `Dispatch` một notification mới cho A.
  2. Manual trên iOS/Android: kiểm tra Settings > Notifications của app vẫn allow; bật/tắt switch app không đổi quyền OS.
- **Kỳ vọng:** (1) cả t1 và t2 nhận 0 push; inbox vẫn có notification; (2) quyền OS không bị server đọc/ghi/đổi; app không gọi API quyền OS; switch chỉ là một giá trị per-account.
- **Kết quả 2026-12-09: NOT RUN (OS branch)** — backend one-switch PASS qua E2E settings; nhánh OS permission chưa có thiết bị thật.

## Nhóm T — Đăng ký/gỡ địa chỉ push (AC27–AC33)

### NTF-T-01 · Đăng ký token hợp lệ: upsert một row, gắn `sid`, cập nhật `last_seen_at`
- **AC:** 27 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A đăng nhập session `s1`; token `t1` chưa có.
- **Bước:** `PUT /v1/users/me/push-tokens` body `{"token":"t1","platform":"ios","device_name":"iPhone 15"}`; đọc DB; gửi lặp cùng token với `platform="android"`, `device_name="Pixel"`.
- **Kỳ vọng:** Lần 1 `200 {registered:true}`; row `user_id=101`, `session_id=s1`, `platform=ios`, `device_name=iPhone 15`, `last_seen_at≈now`. Lần 2 vẫn `200`, **một** row, platform/device_name/last_seen cập nhật, không tạo row thứ hai; token không xuất hiện trong response/log.

### NTF-T-02 · Token thuộc tài khoản khác: 409 khi session cũ còn sống, chỉ chuyển khi đã revoke
- **AC:** 27, 28, 28b · **Loại:** API + DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (e2e + repo)
- **Tiền đề:** `t1` đang thuộc A-s1 (active); B đăng nhập `s3`.
- **Bước:** (a) B PUT `t1` khi s1 active; (b) revoke s1; B PUT `t1` lại.
- **Kỳ vọng:** (a) `409 PUSH_TOKEN_CONFLICT`, `details.field="token"`, row vẫn `user_id=A`; A vẫn nhận push qua t1. (b) `200 {registered:true}`, row chuyển `user_id=B`, `session_id=s3`; A không còn t1; B dispatch gửi t1; không có row trùng token.

### NTF-T-03 · Token/platform/device_name không hợp lệ → 400, không ghi row
- **AC:** 29 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A-s1; chưa có token.
- **Bước:** PUT lần lượt: token `""`; token 513 ký tự; token chỉ khoảng trắng; platform `web`; platform `iOS`; platform `androidx`; device_name 129 ký tự; thiếu token; thiếu platform; token là number; platform là number.
- **Kỳ vọng:** Mỗi request `400 VALIDATION_ERROR`; `details.field` đúng `token` / `platform` / `device_name`; **không row nào** được ghi; `no-store`.

### NTF-T-04 · Biên hợp lệ: token 1/512, device_name 128, platform ios/android
- **AC:** 29 · **Loại:** API + DB · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A-s1; token mới mỗi lượt.
- **Bước:** PUT token dài 1; token dài 512; device_name dài 128; platform ios; platform android; bỏ `device_name`.
- **Kỳ vọng:** Mọi request `200 {registered:true}`; row ghi đúng; token 513/device_name 129 bị từ chối (đối chứng với T-03).

### NTF-T-05 · Cap 10 token: cái cũ nhất bị đẩy ra
- **AC:** 30 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có đúng 10 token; token `"old"` có `last_seen_at` nhỏ nhất; `max_tokens_per_user=10`.
- **Bước:** PUT token `"new"`.
- **Kỳ vọng:** `200`; A vẫn đúng 10 row; `"old"` bị xoá; `"new"` có mặt; 9 token còn lại giữ nguyên; việc xoá + insert nằm trong một transaction.

### NTF-T-06 · Hai đăng ký song song ở ngưỡng cap: khoá `users` giữ đúng 10
- **AC:** 30 · **Loại:** DB · **Ưu tiên:** P1 · **Tự động:** Có (repository, 2 goroutine)
- **Tiền đề:** A có 9 token; hai request PUT `newA`, `newB` chạy song song.
- **Bước:** Chạy song song; đọc DB sau khi cả hai commit.
- **Kỳ vọng:** Cả hai `200`; tổng row = 10; cả `newA`/`newB` có mặt (mới nhất); token cũ nhất bị đẩy; không thời điểm nào A vượt 10 row; không deadlock.

### NTF-T-07 · Gỡ token của mình, lặp lại idempotent
- **AC:** 31 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A-s1 có `t1`.
- **Bước:** `DELETE /v1/users/me/push-tokens` body `{"token":"t1"}`; lặp lại.
- **Kỳ vọng:** Lần 1 `200 {deleted:true}`, row `t1` biến mất; lần 2 `200 {deleted:false}`, không lỗi; token khác không đổi.

### NTF-T-08 · Gỡ token lạ / của người khác → `deleted:false`, không xoá
- **AC:** 31 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có `t1`; B có `tb`; A gửi token không tồn tại và token `tb`.
- **Bước:** DELETE lần lượt `{"token":"unknown"}` và `{"token":"tb"}` bằng token A.
- **Kỳ vọng:** Cả hai `200 {deleted:false}`; row `tb` của B vẫn còn; không lỗi 404; không lộ token tồn tại.

### NTF-T-09 · Token không nằm trong URL/query/log; DELETE đọc body strict
- **AC:** 31 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e + capture log)
- **Tiền đề:** Route chỉ có `DELETE /v1/users/me/push-tokens`; token trong body.
- **Bước:** Gửi DELETE đúng body; gửi `?token=t1` (query) mà không body; gửi body thiếu token; gửi body có field lạ; bật capture access log + app log.
- **Kỳ vọng:** Route không khai báo path/query token; body thiếu/sai → `400 VALIDATION_ERROR`; log (app + access) không chứa `t1`; token không xuất hiện trong error; row chỉ bị xoá bởi body đúng.

### NTF-T-10 · Logout thu hồi session: token bound session đó không nhận push; logout không cần field mới
- **AC:** 32 · **Loại:** API + DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (e2e + fake sender)
- **Tiền đề:** A có `t1`-s1 và `t2`-s2; N1 đã commit; cả hai session active.
- **Bước:** `POST /v1/auth/logout` cho s1 (body như cũ); `Dispatch(N1)`; kiểm tra contract logout.
- **Kỳ vọng:** s1 `is_revoked=true`; `Dispatch` chỉ gửi `t2`, không gửi `t1`; N1 vẫn trong inbox; logout request/response **không** thêm field token/session; token row `t1` có thể còn (client xoá hoặc prune), correctness không phụ thuộc delete.

### NTF-T-11 · Client quên gỡ token: dispatch vẫn không gửi, row bị prune
- **AC:** 32 · **Loại:** DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (repository + fake sender)
- **Tiền đề:** `t1` bound s1; s1 bị revoke trực tiếp (không gọi DELETE); không còn token active khác.
- **Bước:** `Dispatch(N1)`; đọc DB.
- **Kỳ vọng:** `t1` không được chọn; 0 push; `t1` bị `PruneInactiveSessions` xoá (hoặc lần dispatch kế tiếp xoá); N1 vẫn trong inbox; không lỗi.

### NTF-T-12 · Token route thiếu token → 401, không ghi
- **AC:** 33 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A-s1; chưa có token.
- **Bước:** PUT và DELETE với: không header; token hết hạn; refresh token.
- **Kỳ vọng:** Mỗi request `401 UNAUTHORIZED`; không row nào được ghi/xoá; `no-store`.

### NTF-T-13 · Vượt budget token 10/phút → 429, `Retry-After`
- **AC:** 33 · **Loại:** API · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A-s1; budget `token=10/phút`; B không bị ảnh hưởng.
- **Bước:** Gửi 10 request PUT/DELETE xen kẽ; request 11; sau đó B PUT.
- **Kỳ vọng:** Request 11 `429 RATE_LIMITED`; `Retry-After`; `details.retry_after_seconds > 0`; không row nào bị ghi/xoá bởi request bị chặn; B vẫn `200`.

## Nhóm P — Producer write contract (AC34–AC41)

### NTF-P-01 · `InsertTx` ghi trong transaction của caller, không tự commit
- **AC:** 34 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** Postgres thật; A tồn tại; transaction `tx` mở.
- **Bước:** Gọi `InsertTx(ctx, tx, n)` với đủ field; trong `tx` đọc row; từ connection thứ hai đọc row; commit; đọc lại.
- **Kỳ vọng:** Trả `id>0`, `created=true`; row đúng `user_id,type,title,body,target_type,target_id,target_date,idempotency_key`; trong `tx` thấy row; connection khác **không** thấy trước commit; `tx` vẫn dùng được (không bị commit/rollback bởi `InsertTx`); sau commit thấy row.

### NTF-P-02 · Cùng key tuần tự: không tạo row thứ hai, không sửa row cũ
- **AC:** 35 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A có row key `k1`, title/body/target cũ, `read_at` đã set.
- **Bước:** `InsertTx` lại `k1` với title/body/target khác.
- **Kỳ vọng:** `created=false`; trả đúng id cũ; **không** row mới; title/body/target/`read_at` giữ nguyên; không lỗi unique.

### NTF-P-03 · Cùng key, hai transaction song song → đúng một row
- **AC:** 35 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository, 2 goroutine)
- **Tiền đề:** A tồn tại; key `k1` chưa có; hai goroutine mở transaction riêng, cùng user/key, body khác nhau.
- **Bước:** Chạy song song, cả hai commit; đọc DB và kết quả.
- **Kỳ vọng:** Đúng 1 row; một kết quả `created=true`, một `created=false`; cả hai trả cùng id; body là của transaction thắng (không bị ghi đè); không deadlock/lỗi unique ra ngoài.

### NTF-P-04 · Key unique theo user, không unique toàn cục
- **AC:** 36 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A và B cùng dùng key `k1`, chưa có row.
- **Bước:** Insert cho A; insert cho B.
- **Kỳ vọng:** Cả hai `created=true`; mỗi user đúng 1 row; hai row khác `user_id`, cùng key; không conflict chéo.

### NTF-P-05 · Input producer không hợp lệ → `ErrInvalidNotification`, không insert
- **AC:** 37 · **Loại:** DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A tồn tại; bảng trống.
- **Bước:** Bảng case:

| # | Input | Kỳ vọng |
|---|---|---|
| 1 | `idempotency_key=""` | `ErrInvalidNotification` |
| 2 | key dài 201 | `ErrInvalidNotification` |
| 3 | `type=""` | `ErrInvalidNotification` |
| 4 | `type="unknown"` | `ErrInvalidNotification` |
| 5 | `title=""` | `ErrInvalidNotification` |
| 6 | title dài 121 | `ErrInvalidNotification` |
| 7 | `body=""` | `ErrInvalidNotification` |
| 8 | body dài 501 | `ErrInvalidNotification` |
| 9 | chỉ `target_type="memorial"`, `target_id=nil` | `ErrInvalidNotification` |
| 10 | chỉ `target_id=7`, `target_type=nil` | `ErrInvalidNotification` |
| 11 | `target_date` set, cả target_type/id nil | `ErrInvalidNotification` |

- **Kỳ vọng:** Mỗi case trả đúng sentinel; `SELECT count(*)` vẫn 0; không panic. Biên hợp lệ đối chứng: key 200, title 120, body 500, target đủ cặp → insert được.

### NTF-P-06 · Rollback sau `InsertTx` để lại không row
- **AC:** 38 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A; transaction mở.
- **Bước:** `InsertTx`; rollback; đọc DB và unread-count.
- **Kỳ vọng:** Không row; unread-count không đổi; connection khác không bao giờ thấy row.

### NTF-P-07 · Lỗi không phải unique → trả error, caller rollback sạch
- **AC:** 38 · **Loại:** DB · **Ưu tiên:** P1 · **Tự động:** Có (repository)
- **Tiền đề:** A; dùng `user_id` không tồn tại để vi phạm FK (hoặc inject lỗi DB).
- **Bước:** `InsertTx`; nhận error; rollback; đọc DB.
- **Kỳ vọng:** Trả error (không nuốt); không row; rollback thành công; không panic; lỗi không bị map thành `ErrInvalidNotification` nếu là lỗi DB.

### NTF-P-08 · `InsertTx` không push; chỉ push sau commit
- **AC:** 39 · **Loại:** DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake sender + fake tx)
- **Tiền đề:** A; fake sender đếm; transaction mở.
- **Bước:** `InsertTx`; kiểm tra sender; commit; gọi `Dispatch`.
- **Kỳ vọng:** Trước commit sender `0`; sau commit + dispatch sender `1` (hoặc số token); `InsertTx` không tham chiếu sender/FCM; nếu rollback thì dispatch không được gọi.

### NTF-P-09 · `DeleteByTargetTx` xoá đúng target, lặp lại trả 0
- **AC:** 40 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A có 2 row target `memorial:7`, 1 row target `memorial:8`; transaction mở.
- **Bước:** `DeleteByTargetTx(ctx, tx, A, "memorial", 7)`; đọc DB; gọi lại lần 2.
- **Kỳ vọng:** Lần 1 trả `2`; 2 row target 7 mất; row target 8 còn; lần 2 trả `0`, không lỗi; thao tác trong transaction của caller (rollback được — P-11).

### NTF-P-10 · `DeleteByTargetTx` chỉ xoá của user gọi
- **AC:** 41 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A và B mỗi người có 1 row target `memorial:7`; A có thêm target 8.
- **Bước:** A gọi delete target 7.
- **Kỳ vọng:** Row A target 7 mất; row B target 7 **còn**; row A target 8 còn; count trả 1.

### NTF-P-11 · Rollback `DeleteByTargetTx` phục hồi đủ row
- **AC:** 40 · **Loại:** DB · **Ưu tiên:** P1 · **Tự động:** Có (repository)
- **Tiền đề:** A có 2 row target 7; transaction mở.
- **Bước:** Gọi delete; rollback; đọc DB.
- **Kỳ vọng:** Cả 2 row còn nguyên; không xoá một phần; count trả 2 trước rollback.

## Nhóm D — Dispatch push sau commit (AC42–AC49)

### NTF-D-01 · Mỗi token active một message, đủ title/body/data
- **AC:** 42 · **Loại:** UNIT + DB · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** A push true; t1-s1, t2-s2 active; N1 title "Sổ giỗ", body "Còn 3 ngày nữa là giỗ cha", target memorial 7, target_date 2026-12-12; fake sender ghi message.
- **Bước:** `Dispatch(N1)`.
- **Kỳ vọng:** Sender nhận đúng 2 message (t1, t2); mỗi message title/body đúng stored; data có `notification_id="101"`, `type="memorial_reminder"`, `target_type="memorial"`, `target_id="7"`, `target_date="2026-12-12"` (FCM data là string); không đọc tên/note; inbox không đổi; `Dispatch` trả nil.

### NTF-D-02 · Push tắt: không gửi, count skipped, inbox nguyên
- **AC:** 43 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** A push false; t1/t2 active; N1 committed; sender đếm.
- **Bước:** `Dispatch(N1)`.
- **Kỳ vọng:** 0 message; trả nil; kết quả `skipped_account_switch`; N1/read_at/unread-count không đổi; log `notification.push` có result skipped, không có text.

### NTF-D-03 · Không token active: không gửi, skipped, inbox nguyên
- **AC:** 43 · **Loại:** UNIT + DB · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** A push true; không token nào; sau đó chỉ có token gắn session revoked/expired.
- **Bước:** `Dispatch(N1)` trong hai trạng thái.
- **Kỳ vọng:** 0 message; nil error; `skipped_no_token`; N1 vẫn trong inbox; không xoá row.

### NTF-D-04 · Một token lỗi: vẫn gửi token khác, ghi result từng token
- **AC:** 44 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** t1 trả transient, t2 thành công; A push true; N1 committed.
- **Bước:** `Dispatch(N1)`; capture log/metric.
- **Kỳ vọng:** Sender được gọi 2 lần; t2 sent; t1 failed; `Dispatch` **không** trả error làm producer rollback; inbox row + read_at còn; log mỗi token có `notification_id,user_id,token_id,result,error_code` (không token/text).

### NTF-D-05 · FCM `UNREGISTERED`: xoá token đó, không đụng token khác/inbox
- **AC:** 45 · **Loại:** UNIT + DB · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** t1 UNREGISTERED, t2 success; A push true; N1 committed.
- **Bước:** `Dispatch(N1)`; đọc DB.
- **Kỳ vọng:** `t1` bị xoá; `t2` còn; N1 còn; gửi t2 thành công; log `notification.push.token_deleted` với token_id/error_code; không lỗi ra producer.

### NTF-D-06 · `INVALID_ARGUMENT` do token → xoá; payload/bare 404 → giữ token
- **AC:** 45 · **Loại:** UNIT + DB · **Ưu tiên:** P1 · **Tự động:** Có (fake sender)
- **Tiền đề:** Ba lượt: (a) `INVALID_ARGUMENT` có detail `errorCode=UNREGISTERED` hoặc fieldViolations `message.token`; (b) `INVALID_ARGUMENT` do payload (không detail/không nhắc token); (c) bare `404 NOT_FOUND` không kèm `UNREGISTERED`.
- **Bước:** `Dispatch(N1)` mỗi lượt; đọc DB.
- **Kỳ vọng:** (a) token bị xoá; (b) và (c) token **được giữ**, result transient/failed, inbox còn; log error code tương ứng.

### NTF-D-07 · 401/403/429/5xx/network: giữ token, log code, không retry
- **AC:** 46 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake sender)
- **Tiền đề:** Bảng lỗi 401, 403, 429, 500, 503, network error; t1 active; N1 committed.
- **Bước:** Với mỗi lỗi, `Dispatch(N1)`; đếm sender call; đọc DB.
- **Kỳ vọng:** Mỗi lượt gọi sender đúng **1 lần** (không retry); token còn; N1 còn; log error code; `Dispatch` không trả lỗi làm rollback; không push lần hai.

### NTF-D-08 · FCM timeout: cancel, xếp transient, giữ token, không retry
- **AC:** 46, 53 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (httptest/fake sender)
- **Tiền đề:** timeout cấu hình 50ms (test) / 5s (dev); sender block quá timeout; t1 active; N1 committed.
- **Bước:** `Dispatch(N1)`; đo thời gian; đọc DB.
- **Kỳ vọng:** Call bị cancel; trả transient; sender chỉ 1 attempt; token còn; N1 còn; log error code timeout; không retry.

### NTF-D-09 · Log không chứa title/body/tên/note/token/payload
- **AC:** 47 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (capture logger)
- **Tiền đề:** N1 title "Sổ giỗ", body "Ngày mai là giỗ cha"; tên "Nguyễn Văn A", note "ghi chú riêng"; token `fcm-SECRET-t1`; sender lỗi để sinh log.
- **Bước:** `Dispatch(N1)`; thu toàn bộ log ở mọi level.
- **Kỳ vọng:** Không dòng log nào chứa "Sổ giỗ", body, "Nguyễn Văn A", "ghi chú riêng", full token, payload JSON; log chỉ có id (`notification_id`, `user_id`, `token_id`), result, error_code.

### NTF-D-10 · Payload chỉ từ title/body đã lưu; không đọc memorial
- **AC:** 48 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake memorial reader)
- **Tiền đề:** N1 title/body không chứa tên; memorial entry có tên/note; fake memorial reader panic nếu bị gọi.
- **Bước:** `Dispatch(N1)`; đọc message.
- **Kỳ vọng:** FCM title/body bằng đúng stored; không tên/note; memorial reader **không** được gọi; không query bảng memorial.

### NTF-D-11 · Dispatch hai lần: không tạo row thứ hai; push lần hai được phép
- **AC:** 49 · **Loại:** UNIT + DB · **Ưu tiên:** P1 · **Tự động:** Có (fake sender)
- **Tiền đề:** N1 committed; t1/t2 active.
- **Bước:** `Dispatch(N1)` hai lần; đọc DB; đếm sender.
- **Kỳ vọng:** Inbox vẫn 1 row N1; sender nhận 4 message (2 token × 2 lần) — v1 không dedupe push; `read_at`/target không đổi; không lỗi.

### NTF-D-12 · Notification bị xoá giữa commit và dispatch: không panic, không gửi
- **AC:** 44, 49 · **Loại:** UNIT + DB · **Ưu tiên:** P2 · **Tự động:** Có (fake sender)
- **Tiền đề:** N1 commit; xoá row N1 trước khi gọi `Dispatch(101)`.
- **Bước:** `Dispatch(101)`; capture log.
- **Kỳ vọng:** Không panic; sender 0; log `notification.push.load_failed` với notification_id/error class; không tạo row; producer không bị rollback (lỗi chỉ để log).

## Nhóm F — FCM driver (AC50–AC53)

### NTF-F-01 · `pkg/push.Sender` + FCM HTTP v1 đúng path/body; chỉ package FCM gọi FCM
- **AC:** 50 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (httptest)
- **Tiền đề:** Cấu hình project `demo`; httptest thay endpoint; message có token/title/body/data.
- **Bước:** Gọi `Send`; đọc request; grep import toàn repo.
- **Kỳ vọng:** `POST /v1/projects/demo/messages:send`; body `{"message":{"token":...,"notification":{"title":...,"body":...},"data":{...}}}`; `Content-Type: application/json`; không package nào ngoài `pkg/push/fcm` gọi FCM/import client FCM; `pkg/push` chỉ interface/registry.

### NTF-F-02 · ADC đúng scope `firebase.messaging`; không đọc key file/secret
- **AC:** 51 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (fake credential source)
- **Tiền đề:** ADC giả cấp token; config không có field key file.
- **Bước:** `Connect(ctx)`; gọi Send; kiểm tra token source/scope; grep config/repo; capture log.
- **Kỳ vọng:** Scope `https://www.googleapis.com/auth/firebase.messaging`; không đọc `service-account.json`/key từ request/repo/config; không log access token/key; request dùng Bearer token từ ADC.
- **Kết quả 2026-12-09: NOT RUN** — không có ADC thật trong môi trường; chưa có runtime proof cho scope (code review thấy `messagingScope`).

### NTF-F-03 · Push bật nhưng thiếu provider/project/ADC → fail fast, nêu tên key
- **AC:** 52 · **Loại:** UNIT + E2E · **Ưu tiên:** P0 · **Tự động:** Có (startup test)
- **Tiền đề:** `notification.push.enabled=true`; lần lượt thiếu provider, project_id rỗng, ADC không có.
- **Bước:** Khởi động service/`New` sender; đọc exit code/log.
- **Kỳ vọng:** Startup fail (non-zero/error); thông báo nêu đúng key thiếu (`notification.push.provider` / `project_id` / ADC), **không** nêu giá trị secret; không listen port; không panic mơ hồ.

### NTF-F-04 · Push tắt ở dev: no-op sender, một log, route inbox vẫn chạy
- **AC:** 52 · **Loại:** UNIT + E2E · **Ưu tiên:** P0 · **Tự động:** Có (startup test)
- **Tiền đề:** `notification.push.enabled=false`.
- **Bước:** Khởi động; gọi list/unread; `Dispatch`.
- **Kỳ vọng:** Startup `200`/ready; sender là no-op; đúng **một** log nói push off; list/unread trả bình thường; `Dispatch` trả skipped/nil, không gọi FCM.
- **Kết quả 2026-12-09: PASS (chạy lại)** — startup/ready và route inbox PASS; `pushsetup.Build` phát đúng **một** dòng `push disabled; using no-op sender` với `enabled=false`; `TestQA_Notification_DisabledPushLogsOnce` PASS (BUG-QA-NTF-01 đã đóng).

### NTF-F-05 · FCM quá timeout → cancel, transient, không retry
- **AC:** 53 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (httptest)
- **Tiền đề:** httptest sleep 200ms; timeout 50ms; token t1.
- **Bước:** `Send`; đo thời gian; đếm request.
- **Kỳ vọng:** Trả lỗi transient; context bị cancel; đúng 1 request; không retry; token không bị xoá (dispatch xử lý).

### NTF-F-06 · Bảng phân loại status FCM
- **AC:** 46, 53 · **Loại:** UNIT · **Ưu tiên:** P1 · **Tự động:** Có (httptest)
- **Tiền đề:** httptest trả từng status/body.
- **Bước:** Chạy bảng: `200`; `404 UNREGISTERED`; bare `404 NOT_FOUND`; `400 INVALID_ARGUMENT` không detail; `400 INVALID_ARGUMENT` + detail `errorCode=UNREGISTERED`; `400 INVALID_ARGUMENT` + fieldViolations `message.token`; `401`, `403`, `429`, `500`, `503`, timeout, network error.
- **Kỳ vọng:** `200` → sent; `404 UNREGISTERED` và `INVALID_ARGUMENT` **gắn token** (detail/field) → invalid token (dispatch xoá); bare `404 NOT_FOUND`, payload `INVALID_ARGUMENT`, `401/403/429/5xx/timeout/network` → transient (giữ token); không retry trong v1; error code giữ nguyên để log.

### NTF-F-07 · [MANUAL] Push thật trên iOS/Android: permission, deep link, sign-out
- **AC:** 42, 45 · **Loại:** MANUAL · **Ưu tiên:** P1 · **Tự động:** Không — manual/exploratory (A-1)
- **Tiền đề:** Firebase project + APNs key đã cấu hình (A-1); build iOS/Android; user A có token thật; push bật.
- **Bước:**
  1. Cài app, đăng nhập A, cho phép notification; tạo notification mới → nhận push.
  2. Từ chối quyền OS; tạo notification mới → không push, nhưng inbox có.
  3. Tap push → mở đúng notification/target memorial.
  4. Đăng xuất → tạo notification mới → thiết bị không nhận.
- **Kỳ vọng:** (1) push đến đúng text "Sổ giỗ"/body, không tên; (2) inbox đầy đủ, không crash; (3) deep link đúng target; (4) không push sau logout dù client quên gỡ token.
- **Trạng thái:** **NOT RUN** — A-1 chưa có Firebase/APNs.

## Nhóm M — Memorial Phase 10 integration (AC54–AC57)

### NTF-M-01 · Job ghi reminder đúng field, cùng transaction với plan roll
- **AC:** 54 · **Loại:** DB + E2E · **Ưu tiên:** P0 · **Tự động:** Có (repository + job)
- **Tiền đề:** A có memorial 7, anniversary `2026-11-23`, relationship `FATHER`, TZ VN; due `2026-11-22T00:00:00Z` (07:00 VN, còn 1 ngày); job Phase 10 chạy.
- **Bước:** Chạy `ProcessNextDue`/job; đọc DB `notifications` + `memorials`.
- **Kỳ vọng:** Trong cùng transaction: row `type="memorial_reminder"`, `target_type="memorial"`, `target_id=7`, `target_date=2026-11-23`, `idempotency_key="memorial:7:2026-11-23"`, title `"Sổ giỗ"`, body `"Ngày mai là giỗ cha"`; không tên/note; plan roll sang kỳ 2027; commit; sau commit gọi `Dispatch` đúng id một lần.

### NTF-M-02 · Copy theo số ngày còn lại + quan hệ, kể cả `OTHER` và biên TZ
- **AC:** 54 · **Loại:** UNIT + DB · **Ưu tiên:** P0 · **Tự động:** Có (job/domain)
- **Tiền đề:** Bảng case; account TZ VN trừ case LA; relationship lấy từ enum memorial.
- **Bước:** Với mỗi case, chạy job/InsertTx; đọc body.

| Days left | Relationship | Body kỳ vọng |
|---|---|---|
| 0 | FATHER | `Hôm nay là giỗ cha` |
| 1 | MOTHER | `Ngày mai là giỗ mẹ` |
| 3 | GRANDFATHER_PATERNAL | `Còn 3 ngày nữa là giỗ ông nội` |
| 7 | OTHER | `Còn 7 ngày nữa là giỗ người thân` |
| 1 | OTHER | `Ngày mai là giỗ người thân` |

- **Kỳ vọng:** 5/5 đúng; tên "Nguyễn Văn A" không xuất hiện; `OTHER` → "người thân"; biên LA: now `2026-11-22T23:30:00-08:00` (local 22/11, anniversary 23/11) → days left 1 → "Ngày mai...", không phải "Hôm nay"; tính theo TZ tài khoản, không UTC.

### NTF-M-03 · Key đã tồn tại: `created=false`, không push lại, plan vẫn roll
- **AC:** 55 · **Loại:** DB + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (job + fake sender)
- **Tiền đề:** Row key `memorial:7:2026-11-23` đã có; job chạy lại cùng entry; sender đếm.
- **Bước:** Chạy job; đọc DB/plan; đếm sender.
- **Kỳ vọng:** `created=false`; không row mới; sender **0**; plan vẫn roll sang kỳ sau; row cũ không đổi title/body/target/read_at.

### NTF-M-04 · Commit xong mới dispatch; push lỗi không xoá inbox/không đổi plan
- **AC:** 56 · **Loại:** E2E + UNIT · **Ưu tiên:** P0 · **Tự động:** Có (job + fake dispatcher/sender)
- **Tiền đề:** Job tạo row mới; dispatcher thật đọc DB bằng connection riêng; sender fail transient; hook ghi thứ tự commit/dispatch.
- **Bước:** Chạy job; kiểm tra thứ tự; đọc DB.
- **Kỳ vọng:** Dispatch chỉ sau commit (dispatcher thấy row); gọi đúng notification id; push fail chỉ log ids, không trả lỗi làm rollback; row còn; plan đã roll; không notification thứ hai.

### NTF-M-05 · Xoá memorial: xoá reminder cùng transaction; rollback giữ cả hai
- **AC:** 57 · **Loại:** DB + E2E · **Ưu tiên:** P0 · **Tự động:** Có (repository)
- **Tiền đề:** A memorial 7 có 2 reminder trong inbox; A memorial 8 còn.
- **Bước:** Xoá memorial 7 trong transaction (gọi `DeleteByTargetTx("memorial",7)`); commit. Lặp lại với transaction cố tình lỗi/rollback.
- **Kỳ vọng:** Commit: memorial 7 + 2 reminder mất; memorial 8 + reminder 8 còn. Rollback: memorial 7 + 2 reminder **cùng còn**; không xoá một phần.

### NTF-M-06 · Hai lượt job chồng nhau: `SKIP LOCKED` → một row, một push
- **AC:** 54, 55 · **Loại:** DB + E2E · **Ưu tiên:** P1 · **Tự động:** Có (job, 2 goroutine)
- **Tiền đề:** Một entry due; chạy hai job song song.
- **Bước:** Chạy đồng thời; đọc DB/sender.
- **Kỳ vọng:** Một job claim entry, job kia skip; đúng 1 notification; đúng 1 push; plan roll một lần; không deadlock.

### NTF-M-07 · Ngày giỗ đã hết: không tạo notification, plan vẫn roll
- **AC:** 54, 56 · **Loại:** DB + E2E · **Ưu tiên:** P1 · **Tự động:** Có (job)
- **Tiền đề:** Entry due nhưng anniversary đã hết theo TZ tài khoản (LA, now sau 23:59:59 ngày giỗ).
- **Bước:** Chạy job; đọc DB.
- **Kỳ vọng:** Không row notification; không push; plan vẫn roll sang kỳ sau; không lỗi; log skipped-late.

### NTF-M-08 · Lỗi transaction của entry: rollback, entry còn due, không push
- **AC:** 54, 56 · **Loại:** DB + E2E · **Ưu tiên:** P1 · **Tự động:** Có (job, inject lỗi)
- **Tiền đề:** Inject lỗi DB khi insert/plan; entry due.
- **Bước:** Chạy job; đọc DB.
- **Kỳ vọng:** Transaction rollback; không notification; không push; entry vẫn `next_reminder_at <= now()` cho lần sau; log id + failure metric; job tiếp tục entry khác.

## Nhóm X — Security & contract cross-cutting

### NTF-X-01 · Cả 8 route: thiếu/hết hạn/refresh token → 401, không đọc/ghi
- **AC:** 8, 21, 33 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có dữ liệu; bảng 8 operation.
- **Bước:** Gọi từng route với: không header; access token hết hạn; refresh token.
- **Kỳ vọng:** 24 request đều `401 UNAUTHORIZED`; `no-store`; không row/read_at/token nào đổi; handler không chạy.

### NTF-X-02 · `no-store` cho 400/401/404/429/500
- **AC:** 9 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A có dữ liệu; inject lỗi DB cho 500.
- **Bước:** Tạo 400 (limit/cursor/settings/token), 401, 404 (mark read), 429 (budget), 500 (DB down); kiểm tra header.
- **Kỳ vọng:** Mọi response có `Cache-Control: no-store`; 500 body opaque `INTERNAL_ERROR`, không lộ SQL/text; không partial data.

### NTF-X-03 · Budget tách read/write/token, `Retry-After`, per-account
- **AC:** 12, 21, 33 · **Loại:** API · **Ưu tiên:** P1 · **Tự động:** Có (e2e)
- **Tiền đề:** A và B; cấu hình dev 120/60/10 mỗi phút.
- **Bước:**
  1. Exhaust read (list/unread/settings GET) → read route 429; thử write.
  2. Exhaust write (mark-one/read-all/settings PATCH) → write 429; thử token.
  3. Exhaust token (PUT/DELETE) → token 429; thử read.
  4. B gọi cùng route.
- **Kỳ vọng:** Mỗi nhóm 429 đúng route; `Retry-After` + `details.retry_after_seconds`; nhóm khác vẫn chạy; B không bị ảnh hưởng; request bị chặn không đổi DB.

### NTF-X-04 · `user_id`/`sid` chỉ từ token, không từ path/query/body
- **AC:** 1, 18, 27, 31 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A và B; A có N1, B có N5; session A s1.
- **Bước:** Gửi `user_id=202`/`account_id=202` trong query/body cho list, read-all, PUT token; gửi `sid` giả trong body PUT token; gửi path có id người khác.
- **Kỳ vọng:** Không route nào nhận/ghi user_id từ client; list/read-all chỉ đụng A; token row dùng `user_id=101`, `session_id=s1` từ claims; `sid` body bị bỏ qua; response không lộ B.

### NTF-X-05 · Wire shape 8 operation khớp contract v4.2.0
- **AC:** 7, 17, 22, 23, 27, 28b, 31 · **Loại:** API · **Ưu tiên:** P0 · **Tự động:** Có (contract test)
- **Tiền đề:** A có dữ liệu; token; gọi đủ 8 route success + lỗi; thêm nhánh 409 của token.
- **Kỳ vọng:**
  - Envelope đúng `success/data`; error đúng `success/error{code,message,type}/details`.
  - `Notification` đúng 8 field; `target` null hoặc `{type,id}`; `target_date` `YYYY-MM-DD`; `read_at`/`created_at` RFC3339 UTC `Z`.
  - `NotificationPage`: `items` array (không null), `month` `YYYY-MM` hoặc null, `has_more` bool, `next_cursor` string/null.
  - `{id,read_at}`, `{updated}`, `{push_enabled}`, `{registered:true}`, `{deleted:bool}` đúng; 409 trả `PUSH_TOKEN_CONFLICT` + `details.field="token"`.
  - Không field thừa: `user_id`, `idempotency_key`, token, FCM message id.

### NTF-X-06 · Cô lập chéo tài khoản trên list/count/read/delete/token
- **AC:** 1, 13, 17, 31, 41 · **Loại:** API + DB · **Ưu tiên:** P0 · **Tự động:** Có (e2e)
- **Tiền đề:** A và B; N1 A, N5 B; t1 A, tb B; cả hai có target memorial 7.
- **Bước:** A list/count/mark N5/read-all/delete target 7/delete tb; B kiểm tra lại.
- **Kỳ vọng:** A không thấy/không đổi N5; mark N5 → 404; read-all chỉ đổi A; delete target 7 chỉ xoá A; delete tb → false; B giữ nguyên row/count/token; không rò rỉ sự tồn tại.

### NTF-X-07 · Migration `0042`: cột/default/check/unique/index/FK
- **AC:** 34, 35, 36, 40, 42 · **Loại:** DB · **Ưu tiên:** P0 · **Tự động:** Có (migration test)
- **Tiền đề:** Postgres trống; chạy migration `0042` hai lần.
- **Bước:** Chạy migration; `\d notifications`, `\d user_push_tokens`, `\d users`; thử insert vi phạm.
- **Kỳ vọng:**
  - `users.push_notifications_enabled BOOLEAN NOT NULL DEFAULT true`.
  - `notifications` unique `(user_id,idempotency_key)`; check `(target_type IS NULL)=(target_id IS NULL)`; index `(user_id,created_at DESC,id DESC)`, partial unread, target.
  - `user_push_tokens.token` unique; `session_id` FK `user_sessions` ON DELETE CASCADE; platform check ios/android.
  - Chạy lần 2 không lỗi (idempotent/forward-only); insert vi phạm bị chặn.

### NTF-X-08 · Không lộ secret/PII trong log khởi động và FCM
- **AC:** 47, 51 · **Loại:** UNIT · **Ưu tiên:** P0 · **Tự động:** Có (capture logger)
- **Tiền đề:** Push bật; ADC giả; config có project id; N1 có text marker; token marker.
- **Bước:** Khởi động, gửi thử, gây lỗi credential; thu log.
- **Kỳ vọng:** Không log access token, service account key, full FCM token, title/body/tên/note/payload; lỗi cấu hình chỉ nêu tên key; log push chỉ id/result/error_code.

## Traceability — AC → case

Spec dùng **AC1–AC57 + AC28b** làm mã yêu cầu; theo quy tắc giao hàng v1.5, `R-n ≡ AC-n` của spec v1.3. Bảng dưới phủ kín 57 AC số + AC28b.

| AC | Case bao phủ |
|---|---|
| 1 | L-01, X-04, X-06 |
| 2 | L-02, L-03 |
| 3 | L-04, L-18 |
| 4 | L-05, L-06, L-07, L-18 |
| 5 | L-08, L-09 |
| 6 | L-10, L-11 |
| 7 | L-01, L-14, X-05 |
| 8 | L-15, X-01 |
| 9 | L-17, X-01, X-02 |
| 10 | L-04, L-12 |
| 11 | L-13 |
| 12 | L-16, X-03 |
| 13 | R-01, R-12, X-06 |
| 14 | R-02 |
| 15 | R-03 |
| 16 | R-04 |
| 17 | R-05, X-05, X-06 |
| 18 | R-06, R-07, R-13, X-04 |
| 19 | R-08 |
| 20 | R-09 |
| 21 | R-10, R-11, X-01, X-03 |
| 22 | S-01, X-05 |
| 23 | S-02, X-05 |
| 24 | S-03 |
| 25 | S-04, S-05 |
| 26 | S-06 |
| 27 | T-01, T-02, X-04, X-05 |
| 28 | T-02 |
| 28b | T-02 |
| 29 | T-03, T-04 |
| 30 | T-05, T-06 |
| 31 | T-07, T-08, T-09, X-04, X-05, X-06 |
| 32 | T-10, T-11 |
| 33 | T-12, T-13, X-01, X-03 |
| 34 | P-01, P-08, X-07 |
| 35 | P-02, P-03, X-07 |
| 36 | P-04, X-07 |
| 37 | P-05 |
| 38 | P-06, P-07 |
| 39 | P-08 |
| 40 | P-09, P-11, X-07 |
| 41 | P-10, X-06 |
| 42 | D-01, F-07, X-07 |
| 43 | D-02, D-03 |
| 44 | D-04, D-12 |
| 45 | D-05, D-06, F-07 |
| 46 | D-07, D-08, F-06 |
| 47 | D-09, X-08 |
| 48 | D-10 |
| 49 | D-11, D-12 |
| 50 | F-01 |
| 51 | F-02, X-08 |
| 52 | F-03, F-04, F-07 |
| 53 | F-05, F-06 |
| 54 | M-01, M-02, M-07, M-08 |
| 55 | M-03, M-06 |
| 56 | M-04, M-07, M-08 |
| 57 | M-05 |

### Kiểm tra phủ

- **57/57 AC số + AC28b** có ít nhất một case.
- Không AC nào chỉ có case manual: F-07 là case manual bổ sung cho AC42/45/52; các AC này còn case tự động D-01/D-05/D-06/F-03; AC52 có F-04 **PASS** (chạy lại sau fix).
- Kết quả thật: **93 PASS / 0 FAIL / 3 NOT RUN**; không case nào được đánh PASS mà không có test chạy.

## Kết quả chạy — 2026-12-09

### Môi trường và gate

| Hạng mục | Kết quả |
|---|---|
| Worktree / branch | `/Users/chjpcoj/Documents/Programming/Go/workspaces/src/innerlamp-notification`, `feat/notification-inbox`, base `e9b69d2`, không commit |
| Contract / spec | `openapi.yaml` v4.2.0 (8 operation, 409 `PUSH_TOKEN_CONFLICT`), notification v1.3 |
| Go / Postgres / Docker | go1.27.4; PostgreSQL 16.15 (Docker); Docker 29.10.1 |
| `go build ./...` | exit 0 |
| `go vet ./services/appService/... ./pkg/push/...` | exit 0 |
| `gofmt -l` (notification/push/memorial job files) | rỗng |
| `go mod tidy -diff` | exit 0 (không đổi `go.mod`/`go.sum`) |
| Test nhanh (domain, usecase, handler, cmd, `pkg/push/...`, config, pushsetup, secrets) | **toàn bộ package PASS / 0 FAIL** |
| Repository (Postgres 16.15, `TEST_DB_PORT=55432`) | **PASS / 0 FAIL**, 49.953s |
| E2E (testcontainers, binary thật) | **42 top-level PASS / 0 FAIL**, 166.100s; notification 7/7 subtest, memorial job PASS |
| QA overlay (không commit) | repository **6 PASS**; usecase **2 PASS**; FCM **1 PASS**; E2E **4 PASS** (F-04, cross-account/budget, token log, 500 no-store) |

> Các `TestQA_*` là test QA chạy bằng `go test -overlay` từ file tạm, **không thêm vào repo**. Test gốc của feature nằm trong các package tương ứng.

### Tổng hợp

| PASS | FAIL | NOT RUN | Tổng |
|---:|---:|---:|---:|
| **93** | **0** | **3** | **96** |

**Verdict: PASS (có giới hạn môi trường)** — 0 FAIL sau khi F-04 (AC52) được sửa và chạy lại. 3 case NOT RUN vì thiếu thiết bị/ADC thật (S-06, F-02, F-07), không phải fail.

### Kết quả từng case

| Case | Kết quả | Evidence (test đã chạy) |
|---|---|---|
| L-01 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets`; `TestNotificationFlow_E2E/empty_inbox,_paging,_limits_and_cursor` |
| L-02 | PASS | `TestNotificationFlow_E2E/empty_inbox,_paging,_limits_and_cursor`; `TestNotificationUsecase_ListPageAssembly` |
| L-03 | PASS | `TestNotificationFlow_E2E/empty_inbox,_paging,_limits_and_cursor`; `TestNotificationHandler_ListEmptyItemsIsArray` |
| L-04 | PASS | `TestNotificationUsecase_ListMoreInMonthAndOlder`; E2E paging cùng tháng |
| L-05 | PASS | `TestNotificationFlow_E2E/empty_inbox,_paging,_limits_and_cursor` (month rollover); `TestNotificationUsecase_ListMoreInMonthAndOlder` |
| L-06 | PASS | `TestNotificationUsecase_ListSkipsEmptyMonth` |
| L-07 | PASS | `TestNotificationUsecase_ListSkipsEmptyMonth` (tháng rỗng do xoá) |
| L-08 | PASS | `TestNotificationUsecase_ListLimit` (50/100/1); E2E `limit=2` |
| L-09 | PASS | `TestNotificationUsecase_ListLimit`; `TestNotificationHandler_InvalidLimitAndCursor`; E2E `limit=`, `limit=0` |
| L-10 | PASS | `TestCursorRejectsMalformed`; `TestNotificationUsecase_ListEmptyInbox`; E2E `cursor=not-a-cursor` |
| L-11 | PASS | `TestCursorRejectsMalformed`; `TestMonthBucketDSTAndCursor` |
| L-12 | PASS | `TestNotificationRepository_ListPageKeysetAndMonthBoundary` (cùng timestamp, không skip/repeat) |
| L-13 | PASS | `TestMonthBucketVectors` (10/10); `TestMonthBucketDSTAndCursor` |
| L-14 | PASS | `TestNotificationHandler_ListShape`; E2E contract shape (target/null/target_date/UTC) |
| L-15 | PASS | `TestNotificationFlow_E2E/all_eight_routes_require_auth_and_carry_no-store`; `TestRegisterNotificationRoutes_EveryRouteRequiresAuth` |
| L-16 | PASS | `TestRegisterNotificationRoutes_RateLimitPerGroup` (429, Retry-After, no-store, handler không chạy) |
| L-17 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets` (400/404); routes test (200/401/429); `TestQA_Notification_500NoStore` (500) |
| L-18 | PASS | E2E paging; `TestNotificationUsecase_ListMoreInMonthAndOlder` (has_more/next_cursor) |
| R-01 | PASS | `TestNotificationRepository_UnreadCountAndMarkRead`; E2E unread count 4 |
| R-02 | PASS | `TestNotificationRepository_UnreadCountAndMarkRead` (0 sau read-all); handler unread |
| R-03 | PASS | `TestNotificationRepository_UnreadCountAndMarkRead`; E2E mark-one (UTC) |
| R-04 | PASS | `TestNotificationRepository_UnreadCountAndMarkRead`; E2E mark-one lần hai giữ `read_at` |
| R-05 | PASS | `TestNotificationRepository_UnreadCountAndMarkRead`; `TestNotificationHandler_MarkReadIDRules`; E2E foreign/not-a-number |
| R-06 | PASS | `TestNotificationFlow_E2E/read-all_covers_months_not_loaded` (updated=2) |
| R-07 | PASS | E2E read-all lần hai `updated=0`; repository MarkAllRead |
| R-08 | PASS | `TestNotificationRepository_UnreadCountAndMarkRead` (row còn sau đọc); E2E list |
| R-09 | PASS | `TestNotificationUsecase_ListPageAssembly` (AC20 marker false); E2E unread count sau list |
| R-10 | PASS | `TestRegisterNotificationRoutes_EveryRouteRequiresAuth`; E2E all routes 401 |
| R-11 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets` (write 60 → 429, không đổi) |
| R-12 | PASS | `TestRegisterNotificationRoutes_RateLimitPerGroup` (read group; unread dùng cùng limiter) |
| R-13 | PASS | `TestQA_MarkAllRead_Concurrent` (tổng updated=50, không double count) |
| S-01 | PASS | `TestNotificationFlow_E2E/settings_switch_and_AC24_errors`; `TestNotificationRepository_GetForDispatchAndSettings` |
| S-02 | PASS | `TestNotificationFlow_E2E/settings_switch_and_AC24_errors`; `TestNotificationUsecase_Settings` |
| S-03 | PASS | `TestNotificationHandler_SettingsAC24`; E2E empty/unknown/not-bool |
| S-04 | PASS | `TestDispatch_SkipsAccountSwitchAndNoTokens`; E2E settings off |
| S-05 | PASS | `TestQA_Dispatch_ResumeAfterSwitch` (bật lại, 2 token vẫn nhận) |
| S-06 | NOT RUN | Backend one-switch đã chạy qua E2E settings; nhánh OS permission cần thiết bị thật (A-1) — chưa chạy |
| T-01 | PASS | `TestNotificationFlow_E2E/push_token_lifecycle_and_logout_deactivates_it`; `TestNotificationUsecase_RegisterToken`; `TestPushTokenRepository_UpsertMovesAccountAndCaps` |
| T-02 | PASS | `TestNotificationFlow_E2E/a_token_owned_by_another_active_account_is_a_409` (409 rồi move sau revoke); `TestPushTokenRepository_UpsertMovesAccountAndCaps` (session active dùng DB `now()` + user_id) |
| T-03 | PASS | `TestPushTokenValidation`; `TestNotificationUsecase_RegisterToken`; E2E token blank |
| T-04 | PASS | `TestQA_PushToken_BoundariesAndConcurrentCap` (1/512/128) |
| T-05 | PASS | `TestPushTokenRepository_UpsertMovesAccountAndCaps` (cap 2, cái cũ nhất bị đẩy) |
| T-06 | PASS | `TestQA_PushToken_BoundariesAndConcurrentCap` (2 đăng ký song song, còn đúng 10) |
| T-07 | PASS | `TestNotificationFlow_E2E/push_token_lifecycle_and_logout_deactivates_it`; repository DeleteByToken |
| T-08 | PASS | `TestPushTokenRepository_UpsertMovesAccountAndCaps` (foreign false); E2E delete lần hai |
| T-09 | PASS | `TestQA_Notification_TokenNotLogged`; `TestNotificationHandler_DeleteTokenBlank` |
| T-10 | PASS | `TestNotificationFlow_E2E/push_token_lifecycle_and_logout_deactivates_it` (logout → active=0) |
| T-11 | PASS | `TestPushTokenRepository_ActiveOnlyAndPrune` |
| T-12 | PASS | `TestRegisterNotificationRoutes_EveryRouteRequiresAuth`; E2E all routes 401 |
| T-13 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets` (token 10 → 429, không ghi row) |
| P-01 | PASS | `TestQA_NotificationWriter_TxVisibilityRollbackConflict` (visible in tx, invisible ngoài tx) |
| P-02 | PASS | `TestQA_NotificationWriter_TxVisibilityRollbackConflict` (cùng key không sửa title/body/read_at) |
| P-03 | PASS | `TestNotificationWriter_ConcurrentSameKeyCreatesOneRow` (2 goroutine → 1 row) |
| P-04 | PASS | `TestQA_NotificationWriter_KeyPerUserAndForeignKeyError` (A/B cùng key → 2 row) |
| P-05 | PASS | `TestNotificationLimits` (14 case invalid); `TestNotificationWriter_InsertTxRejectsInvalid` |
| P-06 | PASS | `TestQA_NotificationWriter_TxVisibilityRollbackConflict` (rollback → 0 row) |
| P-07 | PASS | `TestQA_NotificationWriter_KeyPerUserAndForeignKeyError` (FK error trả ra, rollback sạch) |
| P-08 | PASS | `TestMemorialReminderJob_RunCountsAndDispatches` (chỉ dispatch DueSent); writer không có sender |
| P-09 | PASS | `TestQA_DeleteByTargetTx_RepeatZeroAndRollback` (2 → 0); `TestNotificationWriter_DeleteByTargetTx` |
| P-10 | PASS | `TestNotificationWriter_DeleteByTargetTx` (B cùng target 7 còn) |
| P-11 | PASS | `TestQA_DeleteByTargetTx_RepeatZeroAndRollback` (rollback phục hồi 2 row) |
| D-01 | PASS | `TestDispatch_SendsPerTokenWithData` (2 token, title/body/data) |
| D-02 | PASS | `TestDispatch_SkipsAccountSwitchAndNoTokens` (push off → 0) |
| D-03 | PASS | `TestDispatch_SkipsAccountSwitchAndNoTokens` (không token → 0) |
| D-04 | PASS | `TestDispatch_InvalidTokenPrunedTransientKept` (token lỗi, token khác vẫn gửi) |
| D-05 | PASS | `TestDispatch_InvalidTokenPrunedTransientKept` (chỉ token invalid bị xoá) |
| D-06 | PASS | `TestFCM_ErrorClassification` (token-attributed vs payload/bare 404); `TestQA_FCM_TokenFieldClassification` (`message.token` invalid, `message.data.token` transient); `TestDispatch_InvalidTokenPrunedTransientKept` |
| D-07 | PASS | `TestFCM_ErrorClassification` (401/403/429/5xx); `TestDispatch_InvalidTokenPrunedTransientKept` |
| D-08 | PASS | `TestFCM_TimeoutIsTransient`; `TestDispatch_InvalidTokenPrunedTransientKept` |
| D-09 | PASS | `TestQA_Dispatch_LogsNoPIIAndTwiceSendsTwice` (không title/body/token; có ids) |
| D-10 | PASS | `TestDispatch_SendsPerTokenWithData` (title/body đúng stored); dispatcher không có memorial repo |
| D-11 | PASS | `TestQA_Dispatch_LogsNoPIIAndTwiceSendsTwice` (2 lần → 4 message; không writer) |
| D-12 | PASS | `TestDispatch_LoadFailureIsReturned` (load fail trả error, không panic/gửi) |
| F-01 | PASS | `TestFCM_SendSuccess` (path `/v1/projects/test-project/messages:send`, body, auth) |
| F-02 | NOT RUN | Không có ADC thật trong môi trường; code dùng `google.DefaultTokenSource(ctx, messagingScope)` nhưng chưa có runtime proof cho scope |
| F-03 | PASS | `TestFCM_DisabledAndMissingConfig`; `TestNotificationService_E2E_PushEnabledWithoutProjectRefusesToStart`; job fail-fast |
| F-04 | PASS | `TestQA_Notification_DisabledPushLogsOnce` (pushsetup unit + E2E startup log): đúng một dòng `push disabled; using no-op sender`, `enabled=false`; route inbox vẫn chạy |
| F-05 | PASS | `TestFCM_TimeoutIsTransient` (cancel, transient, không retry) |
| F-06 | PASS | `TestFCM_ErrorClassification` (bảng status/body đầy đủ); `TestQA_FCM_TokenFieldClassification` (`message.data.token` giữ token, `message.token` xoá token) |
| F-07 | NOT RUN | **A-1**: chưa có Firebase project + APNs key + thiết bị thật |
| M-01 | PASS | `TestMemorialReminderJob_E2E` (1 row, chạy lần hai không lặp); `TestMemorialReminderJob_DecideDeliversLateInTheDay` (key/body) |
| M-02 | PASS | `TestReminderBodyCopy` (0/1/3, OTHER, ông nội); `TestMemorialReminderJob_DecideDeliversLateInTheDay` (body theo ngày gửi) |
| M-03 | PASS | `TestMemorialReminderJob_E2E` (run 2 vẫn 1 row); `TestMemorialReminderJob_RunCountsAndDispatches` (already-sent không dispatch) |
| M-04 | PASS | `TestMemorialReminderJob_PushFailureDoesNotChangeStats`; `TestMemorialReminderJob_RunCountsAndDispatches` (dispatch sau DueSent) |
| M-05 | PASS | `TestMemorialDeleteRemovesNotifications` (commit xoá cùng transaction); `TestQA_DeleteByTargetTx_RepeatZeroAndRollback` (rollback phục hồi) |
| M-06 | PASS | `TestMemorialReminderStore_ConcurrentClaimsDoNotOverlap` (SKIP LOCKED) |
| M-07 | PASS | `TestMemorialReminderJob_E2E` (anniversary hết ngày → 0 row, plan roll) |
| M-08 | PASS | `TestMemorialReminderStore_InsertFailureRollsBackPlan` (rollback, entry còn due, 0 row) |
| X-01 | PASS | `TestRegisterNotificationRoutes_EveryRouteRequiresAuth`; E2E all 8 routes 401 |
| X-02 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets` (400/404/429); `TestQA_Notification_500NoStore` (500); routes (401) |
| X-03 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets` (read/write/token tách, Retry-After, per-account) |
| X-04 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets` (user_id query bị bỏ qua; token vẫn quyết định) |
| X-05 | PASS | E2E notification + handler; contract v4.2.0 (409 token, target/null, timestamp `Z`, không field thừa) |
| X-06 | PASS | `TestQA_Notification_CrossAccountNoStoreBudgets`; `TestNotificationRepository_UnreadCountAndMarkRead`; `TestPushTokenRepository_UpsertMovesAccountAndCaps` |
| X-07 | PASS | `TestQA_Migration0042_ConstraintsAndIndexes` (default/5 constraint/5 index/pair check) |
| X-08 | PASS | `TestQA_Notification_TokenNotLogged`; `TestNotificationConfigValidate`; E2E fail-fast không lộ secret; secrets resolver: `TestNew_RejectsUnknownProvider`, `TestNew_RefusesDevSecretsOnCloudRun`, `TestNewSecretGetterDefaultsToDevResolver` (không fallback plaintext) |

### Bug

**Không còn bug mở.** `BUG-QA-NTF-01` (F-04/AC52, minor) đã được Dev sửa bằng `pushsetup.Build`: khi `notification.push.enabled=false` phát đúng một dòng `push disabled; using no-op sender` với `enabled=false`; unit `TestQA_Notification_DisabledPushLogsOnce` và E2E startup-log cùng PASS. Không phát hiện bug mới trong lần chạy lại.

### NOT RUN + lý do

| Case | Lý do | Ghi chú |
|---|---|---|
| S-06 | Nhánh OS permission cần thiết bị iOS/Android thật; chưa có thiết bị trong môi trường QA | Backend one-switch đã PASS qua E2E settings; chỉ nhánh OS permission chưa chạy |
| F-02 | Không có ADC/service account thật trong môi trường; chưa có runtime proof cho scope `firebase.messaging` | Code review thấy `google.DefaultTokenSource(ctx, messagingScope)`; không đánh PASS khi chưa chạy |
| F-07 | **A-1**: chưa có Firebase project + APNs key + thiết bị thật | Physical-device push, permission denied, deep link, sign-out |

### Điểm đã chốt / còn mở

| # | Điểm | Kết luận sau chạy |
|---|---|---|
| Q-A1 | AC24 `details.field="push_enabled"` cho key lạ | **Đã chốt**: handler strict decode trả `push_enabled`; `TestNotificationHandler_SettingsAC24` PASS |
| Q-A2 | FCM data khi `target=null` | **Đã chốt**: bỏ toàn bộ key `target_*`; `TestDispatch_SendsPerTokenWithData` PASS |
| Q-A3 | `limit=` rỗng | **Đã chốt**: 400 `INVALID_LIMIT`; E2E PASS; cursor rỗng = không gửi |
| Q-A4 | "blank" cho token/key/title/body | **Đã chốt**: khoảng trắng bị từ chối; `TestNotificationLimits`/`TestPushTokenValidation` PASS |
| Q-A5 | Quyền OS không quan sát được từ server | **Còn mở**: S-06 NOT RUN; cần manual device |
| A-1 | Firebase project + APNs key | **Còn mở**: F-07 NOT RUN |
| TD-4b | Logout không xoá row `user_push_tokens`; prune là backstop | **Còn mở (tech debt)**, không phải bug QA: dispatch join session active nên không push; đã ghi trong `tech-debt.md` |

## Sign-off

| Vai trò | Tên | Kết quả | Ngày |
|---|---|---|---|
| QA (soạn + verify) | ✦ Thí Kiếm ✦ | **PASS — 93 PASS / 0 FAIL / 3 NOT RUN**; 57 AC số + AC28b có case; F-04 chạy lại PASS | 2026-12-09 |
| Dev backend (implement) | ✦ Luyện Khí ✦ | Code notification + Phase 10; F2/F3 hardening + 42 E2E suite PASS | 2026-12-09 |
| Tech Lead (duyệt vòng 2) | ⚔ Đạo Sư ⚔ | Chờ | — |

> **QA sign-off: PASS** — 0 FAIL sau khi F-04/AC52 được sửa và chạy lại. 3 case NOT RUN là giới hạn môi trường, không phải fail: S-06 (OS permission), F-02 (ADC thật), F-07 (Firebase/APNs). TD-4b vẫn là tech debt, không phải bug QA.
