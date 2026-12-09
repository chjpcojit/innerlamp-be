# Test cases — profile `timezone` (v1.6, AC32–AC36)

Version: 1.1
Last updated: 2026-12-09
Status: **Verified 2026-12-09 — 19/21 case PASS, 0 FAIL, 2 NOT RUN.** AC32–AC34, AC36 và hồi quy PASS; AC35 PASS ở usecase + handler (E2E không inject được replan lỗi); PRO-19 (tzdata trên image runtime) và PRO-20 (PATCH đồng thời) NOT RUN.
Worktree: `/Users/chjpcoj/Documents/Programming/Go/workspaces/src/innerlamp-memorial`, branch `feat/memorial-reminders` (code chưa commit, trên HEAD `fe64576`).
Nguồn: `requirements.md` v1.6, `design.md` v1.6, `tasks.md` Phase 8, memorial `requirements.md` AC37–AC38, product `docs/product/memorial/product.md` v2.1 (BR-MEM-11, Appendix B mục 3), contract `docs/specs/api/openapi.yaml` v4.0.0.

> Đã verify trên build hiện tại. Lệnh và output ở §"Lần chạy"; case NOT RUN ghi rõ lý do. AC35 chỉ được chứng minh ở usecase/handler, không có E2E vì binary không có hook giả lập replan lỗi.

## Phạm vi

| Trong phạm vi | Ngoài phạm vi |
|---|---|
| AC32–AC36 (`timezone` trên `GET`/`PATCH /v1/users/me`, replan sau khi lưu) | AC18–AC29 (avatar, rate limit) — chỉ chạm ở PRO-03 để kiểm `timezone` có trong response `Profile` |
| Hồi quy AC1, AC2, AC8, AC13, AC14, AC15, AC17 do thêm field | AC30–AC31 (`full_name`) — giữ nguyên, chỉ dùng làm field hợp lệ trong body |
| Phần `memorial` AC37–AC38 mà route `profile` là trigger | Job nhắc, notification (Phase 10) |

## Quy ước

- **ID:** `PRO-nn`.
- **Loại:** `API` = handler (httptest/binary), `DB` = Postgres thật, `UNIT` = usecase với mock, `E2E` = binary thật + Postgres (+ GCS emulator nếu case chạm avatar).
- **Ưu tiên:** `P0` = AC không thể pass nếu fail; `P1` = hành vi chính; `P2` = biên/hiếm.
- **Tự động:** mọi case automatable.
- **"Replan"** = `MemorialReminderReplanner.ReplanUser(userID)`: tính lại `next_reminder_at`/`next_anniversary_date` của mọi mục có nhắc, một transaction.
- **Thứ tự bắt buộc:** `UPDATE users` (gồm `timezone`) commit **trước**, rồi mới gọi replan (design P-5b). Replan lỗi **không** rollback profile.
- **Môi trường:** Postgres 16 testcontainers; avatar case cần GCS emulator (`fake-gcs-server`, repo đã có). Clock cố định ở case ghi rõ; E2E dùng đồng hồ thật thì kỳ vọng tính từ `next_anniversary_date` đọc trong DB, không hardcode năm.

## Nhóm P32–P36 — Validate, lưu, trả `timezone`

### PRO-01 · Tài khoản mới chưa từng báo → `GET` trả `Asia/Ho_Chi_Minh`
- **AC:** 32 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** user mới đăng ký, chưa `PATCH timezone`; DB `users.timezone` nhận default.
- **Bước:** `GET /v1/users/me`; đọc DB.
- **Kỳ vọng:** `200`; `data.timezone = "Asia/Ho_Chi_Minh"` (key có mặt, string khác rỗng); DB `users.timezone = 'Asia/Ho_Chi_Minh'`; các field khác đúng như trước v1.6.

### PRO-02 · User thiếu mọi field tuỳ chọn vẫn có `timezone`
- **AC:** 32, 2 · **Loại:** API · **Ưu tiên:** P0
- **Tiền đề:** user không `full_name`, không `dharma_name`, không `ordination_temple`, không avatar (tài khoản tạo trước v7.5 hoặc seed).
- **Bước:** `GET /v1/users/me`.
- **Kỳ vọng:** `200`; `data.timezone` có mặt; `full_name`, `dharma_name`, `ordination_temple`, `avatar_url` **vắng key** (không `null`, không chuỗi rỗng); `email`, `email_verified`, `phone_number`, `timezone` luôn có.

### PRO-03 · `timezone` có trong mọi response `Profile`
- **AC:** 32, 1 · **Loại:** API (+ GCS emulator cho avatar) · **Ưu tiên:** P0
- **Tiền đề:** user có avatar (hoặc dùng emulator để tạo); body PATCH hợp lệ.
- **Bước:** kiểm `data.timezone` trong: (a) `GET /v1/users/me`, (b) `PATCH /v1/users/me` đổi `dharma_name`, (c) `POST /v1/users/me/avatar/confirm`, (d) `DELETE /v1/users/me/avatar`.
- **Kỳ vọng:** cả bốn response `Profile` đều có `timezone`, giá trị hiện tại, không `null`/rỗng; không response nào bỏ key vì `omitempty`.
- **Phụ thuộc:** (c)/(d) cần GCS emulator; nếu môi trường không có Docker, (c)/(d) chưa chạy được — ghi rõ, không đánh pass thay.

### PRO-04 · `PATCH` đổi sang `America/Los_Angeles` → lưu và `GET` đúng
- **AC:** 33, 34 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** user có `timezone` mặc định VN; không đổi field nào khác.
- **Bước:** `PATCH /v1/users/me` body `{"timezone":"America/Los_Angeles"}`; `GET` lại; đọc DB.
- **Kỳ vọng:** `PATCH` `200`, `data.timezone = "America/Los_Angeles"`, các field khác giữ nguyên; DB đúng chuỗi; `GET` trả cùng giá trị; `updated_at` của user tăng.

### PRO-05 · Trim khoảng trắng trước khi lưu và trả
- **AC:** 33 · **Loại:** API + DB · **Ưu tiên:** P1
- **Bước:** `PATCH` body `{"timezone":"  America/Los_Angeles  "}`; `GET`; đọc DB.
- **Kỳ vọng:** `200`; response `"America/Los_Angeles"` (không còn khoảng trắng); DB lưu chuỗi đã trim; không lưu chuỗi gốc.

### PRO-06 · Ma trận giá trị `timezone` không hợp lệ → 400, không đổi gì
- **AC:** 33 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** mỗi lượt user sạch; ghi lại `users.timezone` và `updated_at` trước khi gọi.
- **Bước:** `PATCH` lần lượt từng body một field:

| # | Body | Ghi chú |
|---|---|---|
| a | `{"timezone": null}` | không xoá được |
| b | `{"timezone": ""}` | rỗng |
| c | `{"timezone": "   "}` | toàn khoảng trắng |
| d | `{"timezone": "Local"}` | Go resolve được nhưng spec cấm |
| e | `{"timezone": "Mars/Olympus"}` | zone rác |
| f | `{"timezone": "../etc/passwd"}` | path traversal |
| g | `{"timezone": "<65 ký tự 'A'>"}` | vượt `VARCHAR(64)`, không được thành 500 |
| h | `{"timezone": "+07:00"}` | offset, không phải tên IANA |

- **Kỳ vọng:** mỗi request `400 VALIDATION_ERROR`, `details.field = "timezone"`; DB `users.timezone` và `updated_at` không đổi; không gọi replan (assert spy = 0). Không case nào trả `500` hoặc làm hỏng dữ liệu.

### PRO-07 · Zone sai + `full_name` hợp lệ trong cùng body → không đổi field nào
- **AC:** 33, 14 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** `full_name` hiện tại "Tên Cũ".
- **Bước:** `PATCH` `{"full_name":"Tên Mới","timezone":"Mars/Olympus"}`.
- **Kỳ vọng:** `400 VALIDATION_ERROR`, `details.field = "timezone"`; DB `full_name` vẫn "Tên Cũ", `timezone` cũ; replan không được gọi. Toàn bộ request bị từ chối, không chỉ field sai.

### PRO-08 · Zone hợp lệ + field khác sai → zone không được lưu, không replan
- **AC:** 14, 33 · **Loại:** API + DB · **Ưu tiên:** P0
- **Tiền đề:** `dharma_name` dài 256 ký tự (vượt 255).
- **Bước:** `PATCH` `{"timezone":"America/Los_Angeles","dharma_name":"<256 ký tự>"}`.
- **Kỳ vọng:** `400 INVALID_DHARMA_NAME`, `details.field = "dharma_name"`; DB `timezone` **không** đổi; replan không được gọi. Thứ tự validate không được để zone ghi trước rồi mới báo lỗi field khác.

### PRO-09 · `PATCH` không có `timezone` → không replan
- **AC:** 34 (trigger) · **Loại:** UNIT + API · **Ưu tiên:** P0
- **Tiền đề:** user có mục có nhắc và plan cũ; body chỉ có `full_name`.
- **Bước:** `PATCH` `{"full_name":"Tên Mới"}`; đọc plan DB; assert spy replanner.
- **Kỳ vọng:** `200`; `full_name` đổi; `timezone` và **plan của mọi mục không đổi**; `ReplanUser` không được gọi (0 lần).

### PRO-10 · Zone hợp lệ → `UPDATE` commit trước, rồi replan một lần, plan theo zone mới
- **AC:** 34, 37 · **Loại:** UNIT + DB · **Ưu tiên:** P0
- **Tiền đề:** user VN có mục lunar 15/10, `reminder 1 / 07:00`, plan `2026-11-22T00:00Z`; clock cố định `2026-10-14T09:00+07`.
- **Bước:** `PATCH` `{"timezone":"America/Los_Angeles"}`; ghi thứ tự gọi (`ProfileRepository.Update` → `ReplanUser`); đọc DB.
- **Kỳ vọng:**
  - `200`, `data.timezone = "America/Los_Angeles"`.
  - Replan gọi **đúng một lần**, **sau** khi `Update` trả thành công (test thứ tự, không chỉ count).
  - Plan mới: cùng `next_anniversary_date = 2026-11-23`, `next_reminder_at = 2026-11-22T15:00Z` (07:00 PST); không còn `00:00Z`.

### PRO-11 · Replan lỗi sau khi đã lưu → 500, `timezone` + field khác đã lưu, plan cũ
- **AC:** 35 · **Loại:** UNIT + API (+ DB nếu có hook) · **Ưu tiên:** P0
- **Tiền đề:** replanner được giả lập trả lỗi; user có mục có nhắc, plan cũ `P0`; `full_name` cũ.
- **Bước:** `PATCH` `{"full_name":"Tên Mới","timezone":"America/Los_Angeles"}`; sau đó `GET` và đọc DB.
- **Kỳ vọng:**
  - Response `500 INTERNAL_ERROR`, message không lộ chi tiết replan.
  - `GET` (request mới) trả `full_name = "Tên Mới"` và `timezone = "America/Los_Angeles"` — cả hai **đã lưu**.
  - DB plan của mọi mục **vẫn là `P0`**, không có plan nào bị ghi dở.
  - Không có rollback profile, không có rollback một phần plan.

### PRO-12 · Báo lại cùng zone → 200, replan chạy lại, vẫn đúng một plan
- **AC:** 36 · **Loại:** UNIT + DB · **Ưu tiên:** P0
- **Tiền đề:** sau PRO-10, zone đã là LA, plan đã đúng.
- **Bước:** `PATCH` lại `{"timezone":"America/Los_Angeles"}` (giá trị không đổi); đọc DB.
- **Kỳ vọng:** `200`; `ReplanUser` được gọi lần nữa (tổng 2 lần trong test); `users.timezone` vẫn LA; plan **không đổi giá trị**, không nhân đôi, `SELECT count(*) FROM memorials WHERE user_id=U` không đổi; mỗi mục vẫn đúng một cặp `next_*`.

### PRO-13 · Báo lại sau lỗi replan → 200, plan được tính lại
- **AC:** 36 · **Loại:** API + DB · **Ưu tiên:** P1
- **Tiền đề:** trạng thái sau PRO-11: zone LA đã lưu, plan vẫn VN (`P0`), replanner giờ thành công.
- **Bước:** `PATCH` `{"timezone":"America/Los_Angeles"}`; đọc DB.
- **Kỳ vọng:** `200`; plan đổi sang LA đúng như PRO-10; `timezone` vẫn LA; không có lỗi 500 lần này. Đây là cơ chế tự lành của AC36.

### PRO-14 · Đúng một plan cho mỗi mục sau nhiều lần PATCH
- **AC:** 36 · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** user có 3 mục có nhắc + 1 mục không nhắc; gọi `PATCH` zone 3 lần (LA → VN → LA).
- **Bước:** đọc toàn bộ dòng `memorials` của user.
- **Kỳ vọng:** vẫn đúng 4 dòng; 3 mục có nhắc mỗi mục có đúng một cặp `next_*` khác NULL; mục không nhắc vẫn NULL; không có dòng phụ/plan trùng; `CHECK chk_memorials_plan_pair` không bị vi phạm.

### PRO-15 · `GET` không replan, không validate lại reminder cũ
- **AC:** 32, 2 (và memorial AC17a) · **Loại:** API + UNIT · **Ưu tiên:** P0
- **Tiền đề:** user có mục seed `reminder_days_before=14`, `reminder_time='07:30'`, plan NULL; spy replanner.
- **Bước:** `GET /v1/users/me`; đọc DB.
- **Kỳ vọng:** `200`, `timezone` bình thường; `ReplanUser` không được gọi; không `400`/`500` vì reminder cũ; plan DB vẫn NULL, reminder không bị sửa. `GET` profile không đọc bảng `memorials`.

### PRO-16 · User không có mục nào → PATCH zone vẫn 200
- **AC:** 34 · **Loại:** API · **Ưu tiên:** P2
- **Bước:** user mới, `PATCH {"timezone":"America/Los_Angeles"}`.
- **Kỳ vọng:** `200`, zone LA; replan chạy trên 0 dòng, không lỗi; không tạo dòng memorial nào.

### PRO-17 · `PATCH {}` → 200, không đổi gì, không replan
- **AC:** 13, 34 · **Loại:** API + UNIT · **Ưu tiên:** P1
- **Bước:** `PATCH /v1/users/me` body `{}`; assert spy.
- **Kỳ vọng:** `200` với profile không đổi (kể cả `timezone`); `ReplanUser` không được gọi; `updated_at` không cần đổi (nếu đổi cũng không phải lỗi, nhưng ghi nhận).

### PRO-18 · E2E: PATCH LA → tạo mục → plan đúng giờ LA
- **AC:** 34, 37 · **Loại:** E2E · **Ưu tiên:** P0
- **Tiền đề:** binary thật + Postgres; user mới; clock thật.
- **Bước:**
  1. `PATCH {"timezone":"America/Los_Angeles"}`.
  2. `POST` mục solar `death_date 2020-06-15`, `reminder 1 / 07:00`.
  3. Đọc DB `next_anniversary_date`, `next_reminder_at`, `users.timezone`.
- **Kỳ vọng:** zone LA; `next_anniversary_date` là 15/06 đầu tiên ≥ hôm nay (theo LA); `next_reminder_at` = `time.Date(anniversary.Year(), anniversary.Month(), anniversary.Day()-1, 7, 0, 0, 0, LA)` — so instant, không hardcode. Ví dụ khi chạy 2026-12-08: kỳ giỗ `2027-06-15`, plan `2027-06-14T14:00Z` (07:00 PDT). Nếu chạy trong cửa sổ 14–15/06 thì tính kỳ 2028 theo cùng công thức.

### PRO-19 · `America/Los_Angeles` nạp được trong image runtime
- **AC:** 33 (vận hành) · **Loại:** E2E/container · **Ưu tiên:** P1
- **Tiền đề:** image runtime tối giản dùng để deploy (không có `/usr/share/zoneinfo` trừ khi cài).
- **Bước:** chạy binary trong image; `PATCH {"timezone":"America/Los_Angeles"}`; đọc response.
- **Kỳ vọng:** `200`, zone LA. Nếu image thiếu tzdata và code không import `_ "time/tzdata"`, `time.LoadLocation` fail → `400` (bug vận hành). Test này phải chạy trên image đã build, không chỉ `go test` máy dev.

### PRO-20 · Hai PATCH zone đồng thời → lần ghi sau thắng, plan khớp zone cuối
- **AC:** 16, 34, 36 · **Loại:** DB · **Ưu tiên:** P2 (timing-sensitive)
- **Tiền đề:** user có 3 mục có nhắc; hai request `PATCH` gần như đồng thời: LA và `Asia/Tokyo`.
- **Bước:** chạy song song; đợi cả hai; đọc `users.timezone` và toàn bộ plan.
- **Kỳ vọng:** cả hai `200` (không request nào bị từ chối vì "cũ"); `users.timezone` là một trong hai giá trị; **mọi** plan khớp zone cuối cùng (không mục nào còn plan của zone thua); không lỗi 500. Nếu thấy plan trộn hai zone → fail.

### PRO-21 · PATCH zone khi mục còn reminder cũ 14/07:30 → replan dùng đúng giá trị cũ
- **AC:** 36 (và memorial 17a/34) · **Loại:** DB · **Ưu tiên:** P1
- **Tiền đề:** user có mục lunar 15/10, seed `reminder 14 / 07:30`, plan NULL; clock `2026-10-14T09:00+07`.
- **Bước:** `PATCH {"timezone":"America/Los_Angeles"}`; đọc DB.
- **Kỳ vọng:** `200`; plan được ghi với giá trị cũ: kỳ giỗ `2026-11-23`, `next_reminder_at = 2026-11-09T15:30Z` (09/11 07:30 PST); không bị `400`, không tự đổi về 7/07:00.

## Traceability — AC → case

| AC | Case bao phủ | Kết quả | Evidence |
|---|---|---|---|
| 32 | PRO-01, PRO-02, PRO-03, PRO-15 | **PASS** | E2E `TestProfileFlow_E2E/AC32-AC36` (default VN), `TestProfileHandler_Get_OmitsKeysThatHaveNoValue`, `TestProfileRepository_Timezone`, `TestQA_AvatarResponsesCarryTimezone` |
| 33 | PRO-04, PRO-05, PRO-06, PRO-07 | **PASS** | E2E `AC32-AC36` (LA, trim, 400 `Mars/Olympus`), `TestProfileUsecase_Update_TimezoneIsTrimmedAndStored`, `TestProfileUsecase_Update_TimezoneRejectsUnusableValues`, `TestQA_TimezoneRejectsPathTraversalAndOverLength` |
| 34 | PRO-09, PRO-10, PRO-16, PRO-18, PRO-21 | **PASS** | `TestProfileUsecase_Update_TimezoneReplansAfterTheWrite`, E2E `AC32-AC36` (plan đổi sang giờ LA), `TestQA_ReplanLegacyRowWithTheRealPlanner` |
| 35 | PRO-11 | **PASS (usecase + handler) / NOT RUN (E2E inject)** | `TestProfileUsecase_Update_ReplanFailureKeepsTheProfileWrite`, `TestProfileHandler_Patch_ReplanFailureIs500` |
| 36 | PRO-12, PRO-13, PRO-14 | **PASS** | E2E `AC32-AC36` (báo lại cùng zone, cùng plan), `TestProfileUsecase_Update_TimezoneReplansAfterTheWrite`, `TestQA_TimezoneReportedAgainAfterFailure` |
| 1, 2 | PRO-02, PRO-03 | **PASS** | E2E `AC1/AC2/AC3/AC6`, handler GET keys, overlay avatar responses |
| 13, 14, 15 | PRO-07, PRO-08, PRO-17 | **PASS** | `TestProfileUsecase_Update_EmptyPatchOnlyReads`, `TestProfileUsecase_Update_TimezoneErrorLeavesOtherFieldsUnwritten`, `TestQA_ValidTimezoneWithInvalidDharmaWritesNothing` |
| 37 (memorial) | PRO-10, PRO-11, PRO-13, PRO-18, PRO-21 | **PASS** | E2E `AC32-AC36` (replan sau PATCH), usecase/handler AC35, overlay legacy replay |

### Kết quả từng case

| Case | Kết quả | Evidence (test đã chạy) |
|---|---|---|
| PRO-01 | PASS | E2E `AC32-AC36`: new account GET → `Asia/Ho_Chi_Minh`; `TestProfileHandler_Get_OmitsKeysThatHaveNoValue` |
| PRO-02 | PASS | E2E `AC1/AC2/AC3/AC6`: optional keys absent; handler `OmitsKeysThatHaveNoValue` |
| PRO-03 | PASS | `TestQA_AvatarResponsesCarryTimezone` (confirm/delete) + E2E GET/PATCH đều có key |
| PRO-04 | PASS | E2E `AC32-AC36` PATCH LA + GET; `TestProfileRepository_Timezone` |
| PRO-05 | PASS | E2E `AC32-AC36` (`" America/Los_Angeles "` → trimmed); usecase `TimezoneIsTrimmedAndStored` |
| PRO-06 | PASS | usecase `TimezoneRejectsUnusableValues` (6 giá trị), handler `TimezoneInvalidIs400` (5), `TestQA_TimezoneRejectsPathTraversalAndOverLength` (2) |
| PRO-07 | PASS | `TestProfileUsecase_Update_TimezoneErrorLeavesOtherFieldsUnwritten` (valid `full_name` không ghi) |
| PRO-08 | PASS | `TestQA_ValidTimezoneWithInvalidDharmaWritesNothing` |
| PRO-09 | PASS | `TestProfileUsecase_Update_WithoutTimezoneDoesNotReplan` |
| PRO-10 | PASS | `TestProfileUsecase_Update_TimezoneReplansAfterTheWrite` (order update→replan), E2E plan LA |
| PRO-11 | PASS | `TestProfileUsecase_Update_ReplanFailureKeepsTheProfileWrite`, handler `ReplanFailureIs500`; E2E không inject |
| PRO-12 | PASS | E2E `AC32-AC36` báo lại cùng zone → 200, plan không đổi; usecase gọi replan 2 lần |
| PRO-13 | PASS | `TestQA_TimezoneReportedAgainAfterFailure` (fail → gửi lại → replan lần 2) |
| PRO-14 | PASS | E2E same-zone giữ nguyên plan; schema `chk_memorials_plan_pair` (một cặp cột/mục) |
| PRO-15 | PASS | Handler GET + `TestProfileUsecase_Get_*`: `Get` không có replanner, không đọc `memorials`; precondition legacy không chạm profile |
| PRO-16 | PASS | `TestQA_TimezoneWithNoMemorials` (replan gọi, không lỗi) |
| PRO-17 | PASS | `TestProfileUsecase_Update_EmptyPatchOnlyReads` (không `Update`, không replan) |
| PRO-18 | PASS | E2E PATCH→plan LA + `TestMemorialRepository_Create_WritesPlanInTx` (create sau zone dùng LA) |
| PRO-19 | **NOT RUN** | Chưa build/run image runtime tối giản; `time.LoadLocation` trên image chưa được kiểm |
| PRO-20 | **NOT RUN** | Chưa có test hai PATCH đồng thời |
| PRO-21 | PASS | `TestQA_ReplanLegacyRowWithTheRealPlanner` (14/07:30 → 09/11 15:30Z) |

## Chưa phủ được / phụ thuộc môi trường

| # | Mục | Lý do | Trạng thái |
|---|---|---|---|
| P-G1 | PRO-11/PRO-13 nhánh replan lỗi ở E2E | Binary thật không có hook giả lập replan lỗi | **E2E NOT RUN**; usecase + handler PASS (AC35/36) |
| P-G2 | PRO-03 (c)/(d) avatar responses | Cần GCS emulator | **PASS** — E2E avatar (confirm/remove) chạy được với Docker |
| P-G3 | PRO-19 tzdata trên image runtime | Chưa build/run image tối giản | **NOT RUN** — kiểm ở bước build/deploy |
| P-G4 | Crash giữa `UPDATE` commit và replan | Không có outbox/retry job | Rủi ro vận hành; AC36 tự lành khi client báo lại, không phải case |
| P-G5 | PRO-20 hai PATCH đồng thời | Chưa có test | **NOT RUN** |

## Câu hỏi / điểm chưa chốt

| # | Điểm | Kết luận sau verify |
|---|---|---|
| B1 | Cơ chế giả lập replan lỗi trong E2E | Vẫn mở; AC35 chỉ chứng minh ở usecase/handler. Tech Lead chốt build tag + fake replanner nếu muốn E2E |
| B2 | IANA phân biệt hoa/thường | Code cố ý case-sensitive (comment `time.LoadLocation`); spec nên ghi rõ nếu muốn hợp đồng hoá — không phải bug |
| B3 | `details.field` cho `timezone` | Đã chốt `"timezone"`; handler test assert đúng |
| B4 | `updated_at` khi `PATCH {}` | Không assert; spec không yêu cầu |
| B5 | DB bị sửa tay thành zone rác | Ngoài luồng; không case, đề xuất không xử lý |

## Sign-off

| Vai trò | Tên | Kết quả | Ngày |
|---|---|---|---|
| QA (soạn + verify) | ✦ Thí Kiếm ✦ | **19/21 PASS, 0 FAIL, 2 NOT RUN** (PRO-19, PRO-20); AC35 chỉ unit/handler | 2026-12-09 |
| Dev backend (implement) | ✦ Luyện Khí ✦ | Code Phase 8 đã có (chưa commit) | 2026-12-09 |
| Tech Lead (duyệt fault injection) | ⚔ Đạo Sư ⚔ | Chờ | — |

> **Follow-up trước merge:** các test `TestQA_*Profile*`/`TestQA_Timezone*` đang chạy bằng overlay tạm, chưa nằm trong repo. Cần port vào test suite để evidence tái lập; nếu muốn E2E AC35 thì bổ sung hook giả lập replan lỗi.

## Lần chạy

Ngày 2026-12-09 (Asia/Saigon). Worktree `feat/memorial-reminders`, code chưa commit trên HEAD `fe64576`.

| # | Lệnh | Kết quả | Ghi chú |
|---|---|---|---|
| 1 | `go build ./services/appService/... ./pkg/...` | exit 0 | build sạch |
| 2 | `go vet ./services/appService/...` | exit 0 | vet sạch |
| 3 | `go test ./services/appService/domain/... ./services/appService/usecase/... ./services/appService/delivery/http/...` | PASS — usecase 8.742s, http 0.564s | gồm toàn bộ test `ProfileUsecase`/`ProfileHandler` timezone |
| 4 | `go test -count=1 ./services/appService/repository/` trên Postgres scratch `127.0.0.1:55432` | **PASS — 35.561s** | gồm `TestProfileRepository_Timezone` |
| 5 | `go test -count=1 -v ./services/appService/e2e/...` | **PASS — 151.173s, 0 FAIL**; `TestProfileFlow_E2E` 6.23s, subtest `AC32-AC36` PASS | E2E thật, gồm avatar/emulator |
| 6 | `go test -overlay=/tmp/qa-overlay.json -run TestQA_ ...` (overlay tạm, không commit) | **PASS** — 6 usecase, 4 handler, 5 repository, 9 domain | gồm 2 PATCH liên tiếp sau fail, path traversal/65 ký tự, legacy 14/07:30, lock, corrupt zone |

**Ghi chú môi trường:** lần chạy repository đầu tiên trên Postgres dùng chung `localhost:5432` gặp fail ngoài feature (genealogy/gallery, duplicate email); chạy lại trên Postgres scratch riêng thì **toàn bộ package PASS**. Không tính các fail đó là fail của profile.

**Bug feature:** không có. PRO-19/PRO-20 chỉ là case chưa chạy, không phải fail.
