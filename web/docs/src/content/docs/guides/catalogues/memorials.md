---
title: Sổ giỗ chạp
description: "Endpoint quản lý sổ giỗ chạp của người dùng: thêm, xem, sửa, xoá người đã mất kèm ngày giỗ và nhắc nhở."
---

Sổ giỗ chạp là dữ liệu **riêng tư** của từng người dùng. Khác với các danh mục khác, **mọi endpoint đều cần đăng nhập**: gửi `Authorization: Bearer <access_token>` (xem [Xác thực](/guides/authentication/)). Chủ sở hữu luôn là `user_id` trong token; không có endpoint nào nhận user id từ client, và người này không đọc, sửa, xoá được mục của người khác.

| Thao tác | Endpoint |
| --- | --- |
| Thêm | `POST /v1/memorials` |
| Danh sách của tôi | `GET /v1/memorials` |
| Chi tiết | `GET /v1/memorials/{id}` |
| Sửa (thay thế toàn bộ) | `PUT /v1/memorials/{id}` |
| Xoá | `DELETE /v1/memorials/{id}` |
| Tải lên / thay ảnh | `PUT /v1/memorials/{id}/photo` |
| Gỡ ảnh | `DELETE /v1/memorials/{id}/photo` |

Mỗi người dùng tối đa **100 mục**.

## Server tính ngày giỗ và nhắc

Server tự quy đổi âm/dương theo lịch Việt Nam (UTC+7), tính kỳ giỗ kế tiếp và lưu kế hoạch nhắc để job gửi thông báo. Kế hoạch này là **nội bộ**: response **không** trả `next_reminder_at`/`next_anniversary_date`. App chỉ hiển thị dữ liệu người dùng đã nhập và các lời nhắc đã nhận.

Múi giờ của nhắc thuộc **tài khoản**, không thuộc từng mục: client báo qua `PATCH /v1/users/me` field `timezone` (xem [Hồ sơ cá nhân](/guides/catalogues/profile/)). Chưa từng báo thì server dùng `Asia/Ho_Chi_Minh`.

## Body khi thêm / sửa

`PUT` là **thay thế toàn bộ**: gửi đủ như khi tạo, field tuỳ chọn không gửi sẽ bị xoá. Field lạ (kể cả `id`, `user_id`, `photo_url`, `created_at`) bị từ chối `400 VALIDATION_ERROR`.

| Field | Kiểu | Bắt buộc | Ghi chú |
| --- | --- | --- | --- |
| `full_name` | string | có | Tối đa 100 ký tự sau khi cắt khoảng trắng đầu cuối. |
| `relationship` | string | có | `GRANDFATHER_PATERNAL`, `GRANDFATHER_MATERNAL`, `GRANDMOTHER_PATERNAL`, `GRANDMOTHER_MATERNAL`, `FATHER`, `MOTHER`, `SPOUSE`, `SIBLING`, `CHILD`, `OTHER`. |
| `death_calendar` | string | có | `solar` hoặc `lunar`: lịch người dùng đã nhập. |
| `death_date` | string | một trong hai dạng | Ngày mất **dương lịch** `YYYY-MM-DD`, từ `1900-01-01` đến hôm nay. Dùng khi **biết năm**. |
| `death_day`, `death_month`, `death_leap_month` | int, int, bool | một trong hai dạng | Dùng khi **không biết năm** (không gửi `death_date`). `lunar`: tháng 1–12, ngày 1–30, `death_leap_month` cho biết tháng nhuận. `solar`: không được `death_leap_month: true`. |
| `note` | string | không | Tối đa 1000 ký tự. Rỗng được lưu thành `null`. |
| `reminder` | object | không | `{days_before, time}`. `days_before` ∈ `0`, `1`, `3`, `7`; `time` ∈ `"06:00"`, `"07:00"`, `"12:00"`, `"19:00"`. Thiếu hoặc sai trả `400 VALIDATION_ERROR` với `details.field = "reminder.days_before"` / `"reminder.time"`. Không gửi hoặc `null` = không nhắc. |

:::caution
`reminder.timezone` và `add_to_os_reminder` đã bị **bỏ** ở v4.0.0. Gửi lại hai field đó bị từ chối `400 VALIDATION_ERROR` (field lạ).
:::

:::caution
Nếu người dùng nhập ngày **âm lịch** và biết năm, **client phải đổi sang dương lịch** rồi gửi vào `death_date` (`death_calendar` vẫn là `lunar` để nhớ lịch đã nhập).
:::

### Hai dạng ngày mất

```json title="Biết năm"
{
  "full_name": "Nguyễn Văn A",
  "relationship": "FATHER",
  "death_calendar": "lunar",
  "death_date": "2015-03-04",
  "note": "Nhớ ơn cha",
  "reminder": { "days_before": 3, "time": "07:00" }
}
```

```json title="Không biết năm, âm lịch, tháng nhuận"
{
  "full_name": "Bà ngoại",
  "relationship": "GRANDMOTHER_MATERNAL",
  "death_calendar": "lunar",
  "death_day": 15,
  "death_month": 7,
  "death_leap_month": true
}
```

## Response (`Memorial`)

Thêm trả `201`, sửa trả `200`, cùng một dạng `data`:

| Field | Kiểu | Ghi chú |
| --- | --- | --- |
| `id` | int | Dùng cho `GET/PUT/DELETE /v1/memorials/{id}`. |
| `full_name`, `relationship`, `death_calendar` | string | Như đã gửi. |
| `death_date` | string \| null | Có khi biết năm. |
| `death_day`, `death_month`, `death_leap_month` | int/bool \| null | Có khi không biết năm. |
| `note` | string \| null | |
| `photo_url` | string \| null | URL đọc ảnh **có chữ ký, sống 15 phút** (`memorial.photo_url_ttl`); `null` khi mục chưa có ảnh. Hết hạn hoặc 403 thì `GET` lại mục để lấy URL mới. |
| `reminder` | object \| null | `{days_before, time}`. Dòng ghi trước v4.0.0 có thể mang giá trị ngoài bốn lựa chọn hiện tại (vd. `14` ngày, `07:30`); hiển thị đúng giá trị nhận được. |
| `created_at`, `updated_at` | string | UTC, RFC 3339. |

Response **không** có `next_reminder_at`/`next_anniversary_date`: đó là kế hoạch nhắc nội bộ của server.

`GET /v1/memorials` trả `data.items` (toàn bộ mục, không phân trang), mới thêm trước. Chưa có mục nào thì `items: []`.

`DELETE` là xoá cứng và trả `{"success": true}` (không có `data`). Gọi lại sau khi xoá trả `404`.

## Ảnh của mục

Hai route ảnh cũng cần đăng nhập và chỉ chủ sở hữu mục dùng được.

### Tải lên hoặc thay ảnh — `PUT /v1/memorials/{id}/photo`

- `Content-Type: multipart/form-data`, đúng một part tên `photo`.
- Chỉ nhận **JPEG, PNG, WebP**, tối đa **5 MB** (`memorial.photo_max_bytes`). Server đọc loại từ chính bytes, không tin `Content-Type` của part, và lưu bản đã chuẩn hoá thành JPEG.
- Ảnh cũ (nếu có) chỉ bị xoá sau khi ảnh mới đã lưu xong.
- Mục không tồn tại hoặc của người khác trả `404 MEMORIAL_NOT_FOUND` **trước khi đọc body**, nên không dò được id bằng kích thước upload.
- Response `200` là `Memorial` đầy đủ với `photo_url` mới.

| Lỗi | Khi nào |
| --- | --- |
| `413 PHOTO_TOO_LARGE` | Ảnh (hoặc body) vượt 5 MB. Ảnh cũ không đổi. |
| `415 PHOTO_UNSUPPORTED_TYPE` | Bytes không phải JPEG/PNG/WebP. Ảnh cũ không đổi. |
| `400 VALIDATION_ERROR` | Thiếu part `photo`, body rỗng hoặc không phải multipart. |
| `404 MEMORIAL_NOT_FOUND` | Id không tồn tại hoặc thuộc người khác. |

### Gỡ ảnh — `DELETE /v1/memorials/{id}/photo`

Idempotent: mục chưa có ảnh vẫn trả `200` với `Memorial` không đổi (`photo_url: null`). Object bị xoá khỏi storage; lỗi khi xoá object không làm request thất bại.

## Lỗi

| HTTP | code | Khi nào |
| --- | --- | --- |
| 400 | `VALIDATION_ERROR` | Field sai (xem `details.field`, vd. `reminder.days_before`, `reminder.time`), body sai JSON, field lạ (kể cả `add_to_os_reminder`, `reminder.timezone`), sai Content-Type. |
| 401 | `UNAUTHORIZED` | Thiếu token, token sai/hết hạn, hoặc gửi refresh token thay cho access token. |
| 404 | `MEMORIAL_NOT_FOUND` | Id không tồn tại, không phải số nguyên dương, **hoặc thuộc người khác**. Cả ba trả đúng một phản hồi để không lộ id nào tồn tại. |
| 409 | `MEMORIAL_LIMIT_REACHED` | Đã đủ 100 mục. |
| 413 | `PAYLOAD_TOO_LARGE` | Body vượt 1 MB. |

Cấu trúc đầy đủ và nút gọi thử: [API Reference](/api-reference/). Envelope và mã lỗi chung: [Xử lý lỗi](/guides/error-handling/).
