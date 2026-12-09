# Product Spec — Notifications (Thông báo)

| Field | Value |
|---|---|
| Document type | Product spec — Software Requirements Specification, IEEE 29148-2018 structure |
| Feature | Notifications / Thông báo (`notification`) |
| Feature code | `NTF` — IDs are `BR-NTF-NN`, `FR-NTF-NNN`, `NFR-NTF-NN` |
| Product | InnerLamp |
| Platforms in scope | Backend, Website, iOS, Android |
| Version | 1.1 |
| Last updated | 2026-12-09 |
| Status | confirmed — Q-1…Q-3 settled 2026-12-09; A-1 (Firebase project) remains an environment dependency; the rest is confirmed by ADR-0001, ADR-0002 and the memorial product spec v2.1 |
| Owner / author | Product owner: anh Đức · business analyst |
| API contract | `docs/specs/api/openapi.yaml` (owned by the backend; this spec never restates it) |
| Architecture decisions | ADR-0001 (in-app notifications on every platform, push via FCM on iOS and Android) · ADR-0002 (the backend computes and sends memorial reminders) — both Accepted 2026-10-14 |
| Related product specs | `memorial` (`docs/product/memorial/product.md@2.1`) — first producer: memorial reminders, FR-MEM-008, BR-MEM-12, BR-MEM-13, §3.1.1 copy · `login` — the account and its sessions |
| Downstream | Backend: `docs/specs/features/notification/` · Website: notification list, no push · iOS: list + FCM + permission · Android: list + FCM + permission |

> See `changelog.md` in this folder for the version history. Platform specs cite this file as
> `docs/product/notification/product.md@<version>` plus the IDs they implement.

---

## 1. Introduction

### 1.1 Purpose

This document is the single source of product truth for the notification inbox and push
notifications on every InnerLamp platform. It states what a user can observe and the business rules
behind it, so the backend, the website, the iOS app and the Android app deliver the same behavior.
It replaces the notification decisions scattered across ADR-0001, ADR-0002, the memorial product
spec and the backend memorial spec.

### 1.2 Scope

**In scope:**
- One notification inbox per account, identical on the website, iOS and Android.
- The list of notifications, newest first, loaded one calendar month at a time, with an unread
  count and an unread badge.
- Marking one notification or every notification as read; read state shared by every device.
- Push notifications on iOS and Android only, through the operating system's push service.
- An account-wide switch that turns push off while the inbox keeps receiving notifications.
- Registering a device for push after sign-in, refreshing its address, removing it at sign-out,
  and dropping an address the push service reports as invalid.
- Keeping a notification until the user has read it and after, and removing it when the thing it
  points to is deleted.
- Opening the target of a notification (a memorial entry in v1), including the case where the
  target no longer exists.
- The copy users see for notification situations (Vietnamese, with an English gloss).

**Out of scope:**
- Other notification types (temple announcements, temple events, system messages). The inbox is
  built to carry them, but each type needs its own product spec and producer before it ships.
- Browser push notifications on the website; the website has only the in-app list.
- Email, SMS or Zalo messages; push is the only out-of-app channel.
- A notification preferences screen beyond the single account push switch (per-type, per-time,
  quiet hours, digest).
- Deleting a single notification, a "delete all", or restoring a deleted notification.
- Rich push (images, action buttons, inline reply), scheduled or recurring notifications, and
  notification grouping by type.
- Sending a notification by hand from a back-office screen.
- Reading or changing the operating system's notification permission; that belongs to the device.

### 1.3 Product overview

InnerLamp (Tâm Đăng) is a Vietnamese Buddhist practice app with a lunar calendar, a memorial book,
temples and family features. Several features need to tell a user that something happened or is
about to happen. The product owner decided (ADR-0001) that the server keeps one inbox for every
account, so the website, iOS and Android show the same list, and that iOS and Android also receive a
push notification. The first producer is the memorial book: the server reminds the user before each
giỗ (death anniversary) with the relationship and the days left, never the relative's name
(ADR-0002, memorial FR-MEM-008).

The notification list is reached from the main navigation on every platform. It is not a chat, a
news feed or a temple announcement list; it is the account's record of things InnerLamp has told
the user.

### 1.4 Glossary

| Term | Definition | Not to be confused with |
|---|---|---|
| Notification (thông báo) | One message in the account's inbox, with a type, text, optional target, read state and creation time | A temple announcement (`temple-announcement`), which is data of a temple and has no read state |
| Inbox / notification list (mục Thông báo) | The list of the account's notifications, newest first, one month at a time | The operating system's notification centre, which shows pushes and may be cleared by the user |
| Push notification | A message shown by iOS or Android outside the app, sent through FCM | An in-app notification, which exists only inside the list |
| Read / unread (đã đọc / chưa đọc) | A notification is unread until the user opens it or marks it read; read state is per account, not per device | Seen in the operating system's notification centre, which InnerLamp cannot observe |
| Target (đích) | The thing a notification opens: in v1, one memorial entry | A web address; the target is a product object, and each platform builds its own route |
| Account notification switch | One on/off setting for the whole account that stops push on every device | The operating system's per-device permission, which the user changes in the phone's Settings |
| Month page | The notifications created in one calendar month of the account's time zone, newest first | A fixed number of notifications; a busy month can take more than one load |

### 1.5 References

| Source | What this spec uses |
|---|---|
| ADR-0001 | Inbox on all platforms, push on iOS/Android, storage and delivery model, privacy decision, token cleanup |
| ADR-0002 | The server sends memorial reminders; account time zone; late-delivery rule |
| `docs/product/memorial/product.md@2.1` | FR-MEM-008 (reminder delivery), BR-MEM-12 (removal with the entry), BR-MEM-13 (late reminders), NFR-MEM-02 (privacy), §3.1.1 (copy) |
| `docs/specs/features/memorial/` v4.4 | The backend behavior the first producer already implements; AC40–AC45 wait for this feature |
| `docs/specs/api/openapi.yaml` | The contract; this spec lists what the contract must expose, never its shape |

---

## 2. Overall description

### 2.1 Product perspective

The notification feature is shared infrastructure with a user-facing surface. It sits between:

- **Sign-in** (`login`, `onboarding`): the inbox belongs to the signed-in account, and a device is
  registered for push against the session created at sign-in.
- **Memorial book** (`memorial`): the first producer, which creates a reminder for one entry and
  one anniversary (ADR-0002).
- **Future producers** (`temple-announcement`, `temple-event`, …): they add a type and use the same
  inbox, list, read state and push path.
- **The operating system's push service**: FCM for both iOS and Android (ADR-0001).

External capabilities, by role: FCM delivers push to the apps; the operating system asks the user
for notification permission; the backend stores the inbox and the device addresses.

### 2.2 Product functions

- Open the notification list and load older notifications a month at a time (FR-NTF-001).
- See how many notifications are unread and mark one or all as read (FR-NTF-002).
- Open a notification's target, including the case where the target is gone (FR-NTF-003).
- Receive a push on every signed-in mobile device, with relationship-only text (FR-NTF-004).
- Turn push off for the account while keeping the inbox (FR-NTF-005).
- Keep receiving inbox notifications when the device denies push, with a hint to allow it
  (FR-NTF-006).
- Stop push to a device at sign-out (FR-NTF-007).
- Receive memorial reminders as the first notification type (FR-NTF-008).

### 2.3 User classes and characteristics

| Actor | Description | Permissions |
|---|---|---|
| Guest | Not signed in | Cannot open the notification list or change settings (FR-NTF-001) |
| Signed-in user | Owner of exactly one inbox | Sees and marks only their own notifications; controls push for the account (BR-NTF-01, BR-NTF-04) |
| Producer (system) | A backend feature that creates a notification for a user | Writes one notification per real event; never chooses a different user (BR-NTF-06) |

### 2.4 Operating environment

| Platform | In scope | Notes |
|---|---|---|
| Backend | yes | Stores the inbox, read state, account switch and device addresses; sends push through FCM |
| Website | yes | Notification list, unread badge, read state, account switch; no push |
| iOS | yes | Notification list, read state, account switch, FCM push, permission prompt, deep link on open |
| Android | yes | Notification list, read state, account switch, FCM push, permission prompt, deep link on open |

Network expectation: the list and read actions need a connection. A push may arrive while the
device is offline and is shown by the operating system when it can; the inbox is authoritative when
the app next loads.

### 2.5 Constraints

- **Privacy:** a push must not contain the name of a deceased relative, a note, or any other
  personal family data (NFR-MEM-02, ADR-0001). The name may appear only inside the app, in the
  notification detail.
- **One inbox, three platforms:** the website, iOS and Android show the same notifications and the
  same read state (ADR-0001).
- **Mobile-only push:** the website has no push channel in v1 (ADR-0001).
- **Best-effort push:** a failed push never removes the notification from the inbox; the inbox is
  the source of truth (ADR-0001).
- **Account time zone:** the calendar month that a page covers is computed in the account's time
  zone, the same zone the memorial reminder uses (BR-MEM-11).
- **One reminder per entry and anniversary:** the producer's identity for an event prevents a
  duplicate (BR-MEM-13).
- **Scale:** under 10,000 users in the first year; low notification volume (a few per user per
  month), so a queue and a separate push worker are not justified (ADR-0001).

### 2.6 User documentation

N/A — the list, the empty state, the unread badge and the switch explain themselves; the
permission-denied message points to the device Settings.

### 2.7 Assumptions and dependencies

- **ADR-0001 (Accepted 2026-10-14):** the server keeps one inbox per account; the website, iOS and
  Android show it; iOS and Android also receive push through FCM.
- **ADR-0002 (Accepted 2026-10-14):** the backend computes memorial reminders and creates the
  notification; the account time zone decides "today" and the local hour.
- **Assumptions:**
  - **A-1 — Firebase project:** a Firebase project exists per environment and the APNs key is
    uploaded to it; the owner registers both. Until then, push QA and production delivery are
    blocked, while the inbox, the list and the read state work.
  - The product is not released; there is no old notification data to migrate or keep compatible
    with (memorial §2.7).
  - The backend's scale stays under 10,000 users and a few notifications per user per month.
  - The app knows whether the device currently allows push; the server does not (FR-NTF-006).
- **Dependencies:** sign-in on every platform; the account time zone (BR-MEM-11); the memorial
  book for the first producer; FCM and a Firebase project per environment.

> ⚠️ Not confirmed: the Firebase project(s) and APNs key are not registered yet — this blocks
> device push QA and production delivery, not the inbox, the list or the read state. (A-1)

---

## 3. Specific requirements

### 3.1 External interface requirements

#### 3.1.1 User interfaces

- **Notification list.** A screen titled "Thông báo" (notifications), reached from the main
  navigation on every platform and carrying an unread count badge. Newest first, grouped by month,
  one calendar month per load; a "Tải thêm" (load more) control appears while older notifications
  exist. Each row shows the notification text, its time, and an unread marker. Opening a row marks
  it read and opens its target. A "Đọc tất cả" (mark all read) action is available. The empty state
  explains what will appear here.
- **Notification detail.** Inside the app, a memorial reminder shows the relative's name, the solar
  anniversary date with its weekday, and the reminder text; the name is read from the memorial
  entry, never from the push. Selecting the notification opens the entry.
- **Notification settings.** One account-wide switch labelled "Thông báo đẩy" (push notifications)
  with a short explanation that turning it off stops push on every device while reminders stay in
  the notification list. Reached from the notification list and from the account/profile settings
  where the platform keeps its settings.
- **Device permission.** When the operating system does not allow push, the notification list still
  shows everything and the reminder/settings screen explains how to allow push, with a control that
  opens the device Settings.
- **Navigation.** Main navigation → notification list → notification detail/target. The list is
  not a modal and does not replace the platform's main navigation.

Layout: the design prototype. User-facing copy (Vietnamese, with an English gloss). A platform may
adjust punctuation and line breaks but not the meaning; `{…}` is filled in by InnerLamp. The inbox,
settings, empty/error and permission copy is drafted in this v1.0 for review; the memorial reminder
copy is quoted from `docs/product/memorial/product.md@2.1` §3.1.1.

| Situation | Copy |
|---|---|
| List title | "Thông báo" (notifications) |
| Empty list | "Chưa có thông báo nào." (no notifications yet) |
| Empty hint | "Lời nhắc giỗ và tin từ InnerLamp sẽ xuất hiện ở đây." (memorial reminders and news from InnerLamp will appear here) |
| Load more | "Tải thêm" (load more) |
| Mark all read | "Đọc tất cả" (mark all read) |
| Marked all | "Đã đánh dấu tất cả là đã đọc." (all marked as read) |
| Could not load | "Chưa tải được thông báo. Vui lòng thử lại." (could not load notifications, please try again) |
| Could not mark read | "Chưa đánh dấu được. Vui lòng thử lại." (could not mark as read, please try again) |
| Settings entry | "Cài đặt thông báo" (notification settings) |
| Push switch | "Thông báo đẩy" (push notifications) |
| Push switch description | "Tắt để không nhận thông báo đẩy trên mọi thiết bị. Lời nhắc vẫn có trong mục Thông báo." (turn off to stop push on every device; reminders stay in the notification list) |
| Push switch, on | "Đang bật" (on) |
| Push switch, off | "Đang tắt" (off) |
| Push not allowed on the device | "Bạn sẽ chỉ thấy lời nhắc trong mục Thông báo. Mở Cài đặt để bật thông báo đẩy." (you will only see reminders in the notification list; open Settings to allow push), with "Mở Cài đặt" (open Settings) |
| Push title, memorial reminder | "Sổ giỗ" (memorial book) |
| Notification, on the day | "Hôm nay là giỗ {quan hệ}" (today is the anniversary of {relationship}) |
| Notification, 1 day before | "Ngày mai là giỗ {quan hệ}" (tomorrow is the anniversary of {relationship}) |
| Notification, 3 or 7 days before | "Còn {n} ngày nữa là giỗ {quan hệ}" ({n} days until the anniversary of {relationship}) |
| Notification detail, inside the app only | "{tên} · {ngày dương, thứ}" ({name} · {solar date, weekday}) |
| Target entry no longer exists | "Mục này không còn trong sổ giỗ." (this entry is no longer in the memorial book) |

{quan hệ} is the relationship in lower case (cha, mẹ, ông nội, …); for "khác" (other) it is "người
thân" (relative). The relative's name never appears in a push notification (NFR-NTF-01). The
memorial copy is quoted from `docs/product/memorial/product.md@2.1` §3.1.1 and is not re-decided
here.

#### 3.1.2 Hardware interfaces

Push notifications on iOS and Android (FR-NTF-004). The website has no hardware interface.

#### 3.1.3 Software interfaces

The product needs the backend to: keep one inbox per account; store read state and the account push
switch; keep the push address of each signed-in device; create a notification exactly once per
producer event; send it through FCM; and remove a notification when its target is deleted. The
contract is `docs/specs/api/openapi.yaml`; the contract needs are in Appendix B.

#### 3.1.4 Communication interfaces

Push to iOS and Android through FCM (ADR-0001), authenticated with the backend's own service
identity. No SMS, email or Zalo. The website receives nothing outside its own requests.

### 3.2 Business rules

**BR-NTF-01 — One private inbox per account**
- **Rule:** Every signed-in account has exactly one notification inbox. It contains only that
  account's notifications, is identical on the website, iOS and Android after sign-in, and no other
  account can see or change it. A guest cannot open it. Another account's notification is
  indistinguishable from a missing one.
- **Examples:** a reminder read on the iPhone shows as read on the website; user B opening user A's
  notification sees "not found"; a guest is asked to sign in.
- **Computational:** no
- **Applies to:** Backend, Website, iOS, Android
- **Source:** ADR-0001; memorial BR-MEM-01

**BR-NTF-02 — Two delivery channels, one source of truth**
- **Rule:** Every notification appears in the in-app list on all three platforms. On iOS and
  Android it is also sent as a push to every device where the user is signed in. The website has no
  push. The inbox is authoritative: a push that fails, is not allowed, or arrives late never
  removes the notification from the list.
- **Examples:** push denied on one phone → the reminder is still in the list on every platform;
  FCM down → the reminder is in the list and no push arrives; reading on the website does not
  require the push to have arrived.
- **Computational:** no
- **Applies to:** Backend, Website, iOS, Android
- **Source:** ADR-0001; memorial FR-MEM-008

**BR-NTF-03 — Read state, retention and month pages**
- **Rule:** A notification is unread until the user opens that notification or marks it read;
  opening the notification list alone does **not** mark anything read (Q-1, 2026-12-09). Read state
  belongs to the account and is shared by every device. "Đọc tất cả" marks every unread notification
  of the account, including months not loaded (Q-3, 2026-12-09). Reading never deletes a
  notification; the list keeps it, newest first, one calendar month of the account's time zone at a
  time, and read notifications are kept indefinitely in v1 — there is no time-based deletion (Q-2,
  2026-12-09). A notification is removed when the thing it points to is deleted (in v1, a memorial
  entry) or when the account is deleted. The number of unread notifications is shown as a badge.
- **Examples:** open the list → the badge stays; open one notification → that one becomes read;
  mark all → every unread becomes read, including older months; delete the memorial entry → its
  reminders leave the list.
- **Computational:** yes (which calendar month a notification belongs to) → `rules/month-bucket.json`
- **Applies to:** Backend (month, read state, retention), Website, iOS, Android (display and badge)
- **Source:** ADR-0001; memorial BR-MEM-12; product owner decisions 2026-12-09 (Q-1…Q-3)

**BR-NTF-04 — The account switch turns push off, not the inbox**
- **Rule:** Each account has one push switch, on by default. Turning it off stops push on every
  device of the account at once; notifications still arrive in the inbox and the unread badge still
  counts them. Turning it on again resumes push to the devices still registered, without
  re-registering. The switch is not the operating system's permission: a device that denies push
  simply receives none, and the account switch does not read or change that permission.
- **Examples:** switch off on the website → no phone gets a push, all phones still show the
  reminder; switch on again → the next reminder is pushed; permission denied on one phone → that
  phone gets no push while another phone does.
- **Computational:** no
- **Applies to:** Backend, Website, iOS, Android
- **Source:** ADR-0001 open question resolved 2026-10-14; memorial FR-MEM-008

**BR-NTF-05 — Privacy of notification text**
- **Rule:** A push contains only the relationship and the days left, never the deceased relative's
  name, note, photo or any other family data. The name and the anniversary date may be shown only
  inside the app, in the notification detail, read from the memorial entry. Notification text is
  never written to logs, analytics or crash reports.
- **Examples:** push says "Ngày mai là giỗ cha", never "Ngày mai là giỗ của Nguyễn Văn A"; the
  in-app detail says "Nguyễn Văn A · 23/11/2026, Chủ nhật"; a log line carries ids, not text.
- **Computational:** no
- **Applies to:** Backend, Website, iOS, Android
- **Source:** ADR-0001 resolved question 2026-10-14; memorial NFR-MEM-02

**BR-NTF-06 — One notification per real event**
- **Rule:** A producer identifies the event it notifies about. The same event never creates a
  second notification for the same account, even when the producer retries or two runs overlap. For
  a memorial reminder the event is one entry and one anniversary (BR-MEM-13). Different accounts
  may use the same event identity without colliding.
- **Examples:** the hourly job runs twice for the same entry and anniversary → one reminder; a
  retry after a database error → still one; two users with the same memorial id → one reminder each.
- **Computational:** no
- **Applies to:** Backend
- **Source:** ADR-0001; memorial BR-MEM-13, AC42

**BR-NTF-07 — Signing out stops push to that device**
- **Rule:** When the user signs out on a device, that device stops receiving push for the account.
  Other devices keep receiving. Signing in again on the same device registers it again.
- **Examples:** sign out on a shared phone → no push to that phone; the tablet still gets push;
  sign in again → push resumes.
- **Computational:** no
- **Applies to:** Backend, iOS, Android
- **Source:** ADR-0001; memorial FR-MEM-008

**BR-NTF-08 — A notification opens its target**
- **Rule:** Choosing a notification opens the object it points to. For a memorial reminder that is
  the memorial entry. When the target no longer exists, the app opens the memorial book and tells
  the user the entry is no longer in the book; it does not show an empty detail screen.
- **Examples:** tap a reminder for "Nguyễn Văn A" → that entry opens; tap a reminder whose entry
  was deleted → the book opens with "Mục này không còn trong sổ giỗ."
- **Computational:** no
- **Applies to:** Website, iOS, Android (the backend supplies the target)
- **Source:** memorial FR-MEM-008, BR-MEM-12

**BR-NTF-09 — Notification types**
- **Rule:** Every notification has a type. Version 1 has exactly one type, the memorial reminder
  (`memorial_reminder`). A new type is added by a product spec for its producer and uses the same
  inbox, list, read state and push path; it does not create a second list. A type never changes the
  privacy rule of BR-NTF-05.
- **Examples:** a temple announcement type later → it appears in the same list; a memorial reminder
  → it opens the memorial entry.
- **Computational:** no
- **Applies to:** Backend, Website, iOS, Android
- **Source:** ADR-0001 ("reusable by later features"); memorial is the first producer

**BR-NTF-10 — Late and duplicate reminders**
- **Rule:** A reminder that could not be sent at its moment is still delivered while the anniversary
  day lasts in the account time zone; after that it is skipped and the next anniversary is planned.
  A reminder is never delivered twice for the same entry and anniversary. The inbox may therefore
  show a reminder later than its original moment, but never two for the same anniversary.
- **Examples:** due 22/11 07:00, sent 23/11 09:00 (anniversary day) → delivered; checked 24/11 00:30
  → skipped; two job runs → one reminder.
- **Computational:** yes → reuse `docs/product/memorial/rules/reminder-moment.json` (BR-MEM-13)
- **Applies to:** Backend
- **Source:** memorial BR-MEM-13, AC41–AC42

### 3.3 Functional requirements

#### Reading the inbox

**FR-NTF-001 — Open the notification list**
- **Priority:** Must
- **Platforms:** Website, iOS, Android
- **Risk:** High
- **Description:** WHEN a signed-in user opens the notification list THE SYSTEM SHALL show that
  user's notifications, newest first, grouped by calendar month in the account's time zone, loading
  one month at a time (a busy month may take more than one load), with an unread badge and a way to
  load older months while any remain. WHEN the
  inbox is empty THE SYSTEM SHALL show the empty state and invite the user to come back later.
  WHEN the user is not signed in THE SYSTEM SHALL ask them to sign in and show nothing.
- **Business rules:** BR-NTF-01, BR-NTF-02, BR-NTF-03
- **Verification method:** automated tests per platform + backend month-page tests against
  `rules/month-bucket.json`
- **Source:** ADR-0001; memorial Appendix B item 7
- **Acceptance criteria:**
  ```gherkin
  Scenario: Newest first, one month at a time
    Given the user is signed in and has notifications in November and December 2026
    When the user opens the notification list
    Then the December 2026 notifications are shown newest first
    And a way to load November 2026 is shown

  Scenario: Load the next month
    Given the user is looking at December 2026
    When the user chooses "Tải thêm"
    Then the November 2026 notifications are shown
    And the December notifications are not repeated

  Scenario: Empty inbox
    Given the user is signed in and has no notifications
    When the user opens the notification list
    Then the list shows "Chưa có thông báo nào."
    And it explains that reminders and news will appear there

  Scenario: Guest
    Given the user is not signed in
    When the user opens the notification list
    Then the user is asked to sign in
    And no notification is shown

  Scenario: Could not load
    Given the server cannot be reached
    When the user opens the notification list
    Then the list shows "Chưa tải được thông báo. Vui lòng thử lại."
    And no stale notification is presented as current
  ```

**FR-NTF-002 — Unread count and read state**
- **Priority:** Must
- **Platforms:** Website, iOS, Android
- **Risk:** High
- **Description:** WHEN a signed-in user opens a notification THE SYSTEM SHALL mark that
  notification read for the account and open its target, and the unread badge SHALL decrease by
  one. WHEN the user chooses "Đọc tất cả" THE SYSTEM SHALL mark every unread notification of the
  account read and show zero. WHEN the user only opens the list THE SYSTEM SHALL NOT mark anything
  read. Read state SHALL be shared by every device; reading SHALL NOT remove the notification.
- **Business rules:** BR-NTF-03
- **Verification method:** automated tests per platform and on the backend
- **Source:** ADR-0001; memorial Appendix B item 7
- **Acceptance criteria:**
  ```gherkin
  Scenario: Open one notification
    Given the user has three unread notifications
    When the user opens one of them
    Then that notification is read
    And the unread badge shows two
    And the other two are still unread

  Scenario: Open the list only
    Given the user has three unread notifications
    When the user opens the notification list and reads the text without opening one
    Then all three are still unread
    And the unread badge still shows three

  Scenario: Mark all read
    Given the user has unread notifications in December and November
    When the user chooses "Đọc tất cả"
    Then every unread notification of the account is read
    And the unread badge shows zero
    And the notifications are still in the list

  Scenario: Same read state on another device
    Given the user read a notification on the website
    When the user opens the notification list on the phone
    Then that notification is shown as read
    And the unread badge does not count it
  ```

Q-1 and Q-3 were confirmed on 2026-12-09; the scenarios above are the settled behavior.

**FR-NTF-003 — Open a notification and its target**
- **Priority:** Must
- **Platforms:** Website, iOS, Android
- **Risk:** High
- **Description:** WHEN the user opens a notification THE SYSTEM SHALL open the object it points
  to; for a memorial reminder that is the memorial entry. Inside the app the reminder detail SHALL
  show the relative's name, the solar anniversary date the reminder is about with its weekday, and
  the reminder text.
  WHEN the target no longer exists THE SYSTEM SHALL open the memorial book and tell the user the
  entry is no longer in the book.
- **Business rules:** BR-NTF-08, BR-NTF-05
- **Verification method:** automated tests per platform + backend target tests
- **Source:** memorial FR-MEM-008, BR-MEM-12
- **Acceptance criteria:**
  ```gherkin
  Scenario: Open a reminder for an existing entry
    Given the user has a reminder for "Nguyễn Văn A"
    When the user opens it
    Then the entry "Nguyễn Văn A" is shown
    And the detail shows "Nguyễn Văn A · 23/11/2026, Chủ nhật"

  Scenario: Open a reminder for a deleted entry
    Given "Nguyễn Văn A" was deleted after its reminder was sent
    When the user opens that reminder
    Then the memorial book is shown
    And the user is told "Mục này không còn trong sổ giỗ."
    And no empty detail screen is shown
  ```

#### Receiving push

**FR-NTF-004 — Push on iOS and Android**
- **Priority:** Must
- **Platforms:** iOS, Android
- **Risk:** High
- **Description:** WHEN a notification is created for a user with push on THE SYSTEM SHALL send it
  to every device where the user is signed in and has allowed push, with the title "Sổ giỗ" and the
  relationship-only text of §3.1.1. Choosing the push SHALL open the same target as choosing the
  notification in the list. WHEN the push cannot be delivered THE SYSTEM SHALL still keep the
  notification in the list and SHALL NOT show an error to the user. The website receives no push.
- **Business rules:** BR-NTF-02, BR-NTF-05, BR-NTF-08
- **Verification method:** automated tests on the backend + manual QA on a physical device
- **Source:** ADR-0001; memorial FR-MEM-008
- **Acceptance criteria:**
  ```gherkin
  Scenario: Push before the anniversary
    Given an entry "Nguyễn Văn A", relationship cha, with a reminder 1 day before at 07:00
    And the account time zone is Vietnam time
    And the next anniversary is 23/11/2026
    When the reminder moment is 22/11/2026 07:00 Vietnam time
    Then every signed-in phone that allows push receives "Ngày mai là giỗ cha"
    And the push does not contain "Nguyễn Văn A"
    And the notification list on every platform shows the reminder

  Scenario: Open a push
    Given the user has a reminder for "Nguyễn Văn A" in the notification list
    When the user opens its push
    Then the entry "Nguyễn Văn A" is shown

  Scenario: Push fails
    Given the user has one signed-in phone
    And the push service cannot deliver to it
    When a reminder is created
    Then the reminder is in the notification list
    And no error is shown to the user
    And the next reminder is not affected

  Scenario: Website has no push
    Given the user is signed in only on the website
    When a reminder is created
    Then no push is sent to the website
    And the reminder is in the notification list
  ```

> ⚠️ Not confirmed: the Firebase project and APNs key must be registered before this FR can be
> checked on a physical device — this blocks device QA and production push, not the inbox. (A-1)

**FR-NTF-005 — Account push switch**
- **Priority:** Must
- **Platforms:** Backend, Website, iOS, Android
- **Risk:** High
- **Description:** WHEN a signed-in user turns the account push switch off THE SYSTEM SHALL stop
  push on every device of the account from the next notification, while every notification still
  appears in the list. WHEN the user turns it on again THE SYSTEM SHALL resume push to the devices
  still registered, without signing in again. The switch SHALL be on by default and SHALL NOT change
  the device's operating-system permission.
- **Business rules:** BR-NTF-04
- **Verification method:** automated tests on the backend and per platform
- **Source:** ADR-0001 resolved question 2026-10-14; memorial FR-MEM-008
- **Acceptance criteria:**
  ```gherkin
  Scenario: Turn push off
    Given the account push switch is on
    When the user turns it off on the website
    Then no device of the account receives a push for the next notification
    And the next notification is in the notification list on every platform
    And the unread badge still counts it

  Scenario: Turn push on again
    Given the account push switch is off
    And two phones are still signed in
    When the user turns the switch on
    Then the next notification is pushed to both phones
    And the user does not sign in again

  Scenario: New account
    Given a new account
    Then its push switch is on
  ```

**FR-NTF-006 — Push permission denied on a device**
- **Priority:** Must
- **Platforms:** iOS, Android
- **Risk:** High
- **Description:** WHEN the operating system does not allow push for InnerLamp on a device THE
  SYSTEM SHALL still show every notification in the list on that device, SHALL show a hint that
  push is off and how to allow it, and SHALL NOT keep asking on every launch. WHEN the user allows
  push later THE SYSTEM SHALL register the device and push SHALL resume.
- **Business rules:** BR-NTF-02, BR-NTF-04
- **Verification method:** manual QA on a physical device + automated UI test of the hint
- **Source:** memorial FR-MEM-008; client question 5 resolved 2026-10-14
- **Acceptance criteria:**
  ```gherkin
  Scenario: Permission denied
    Given the device does not allow push for InnerLamp
    When a reminder is sent
    Then no push appears on that device
    And the reminder is in the notification list
    And the list explains how to allow push, with "Mở Cài đặt"

  Scenario: Permission allowed later
    Given the device denied push earlier
    When the user allows push in the device Settings and returns to the app
    Then the device is registered for push
    And the next reminder is pushed to it
  ```

**FR-NTF-007 — Signing out stops push to that device**
- **Priority:** Must
- **Platforms:** Backend, iOS, Android
- **Risk:** High
- **Description:** WHEN a user signs out on a device THE SYSTEM SHALL stop pushing to that device
  for that account. WHEN the user signs in again THE SYSTEM SHALL register the device again. The
  account's other devices SHALL keep receiving push.
- **Business rules:** BR-NTF-07
- **Verification method:** automated tests on the backend + manual QA on a device
- **Source:** ADR-0001; memorial FR-MEM-008
- **Acceptance criteria:**
  ```gherkin
  Scenario: Sign out on one phone
    Given the user is signed in on a phone and a tablet
    When the user signs out on the phone
    Then the phone receives no push for the next notification
    And the tablet still receives it
    And the notification is in the list for the account

  Scenario: Sign in again
    Given the user signed out on the phone
    When the user signs in again on the phone and allows push
    Then the phone receives the next push
  ```

#### Types and producers

**FR-NTF-008 — Memorial reminders are the first type**
- **Priority:** Must
- **Platforms:** Backend
- **Risk:** High
- **Description:** WHEN the memorial reminder job creates a reminder for a due entry THE SYSTEM
  SHALL create exactly one `memorial_reminder` notification in that user's inbox for that entry and
  anniversary, with the target being the memorial entry and the text of §3.1.1. WHEN the same
  entry and anniversary are processed again THE SYSTEM SHALL NOT create a second notification and
  SHALL NOT push again. WHEN the entry is deleted THE SYSTEM SHALL remove its reminders from the
  inbox in the same operation. The notification SHALL NOT contain the relative's name or note.
- **Business rules:** BR-NTF-06, BR-NTF-09, BR-NTF-10, BR-NTF-05
- **Verification method:** automated tests on the backend, including two consecutive job runs
- **Source:** ADR-0001, ADR-0002; memorial AC40–AC45
- **Acceptance criteria:**
  ```gherkin
  Scenario: One reminder per entry and anniversary
    Given an entry "Nguyễn Văn A" is due for its 23/11/2026 anniversary
    When the hourly job runs
    Then one reminder is in the notification list
    And one push is sent to each signed-in phone
    When the job runs again for the same anniversary
    Then there is still one reminder
    And no second push is sent

  Scenario: Delete the entry
    Given "Nguyễn Văn A" has reminders in the notification list
    When the user deletes "Nguyễn Văn A"
    Then its reminders are removed from the notification list
    And no reminder for it is sent afterwards

  Scenario: Push text has no name
    Given an entry "Nguyễn Văn A", relationship mẹ
    When its reminder is sent
    Then the push says "Ngày mai là giỗ mẹ"
    And neither the push nor the stored notification text contains "Nguyễn Văn A"
  ```

### 3.4 Non-functional requirements

- **NFR-NTF-01 — Privacy:** no notification text, push payload, log, metric or trace contains a
  deceased relative's name, note or photo, or a device push address. The push carries only the
  relationship and the days left; the name is shown only inside the app. Measured by a log scan in
  automated tests and by payload assertions. Platforms: all.
- **NFR-NTF-02 — Responsiveness:** the first page of the notification list appears within 2 s on a
  4G connection with 1,000 notifications in the account, and the unread count is available within
  300 ms at the 95th percentile. Measured by a backend load test and a device check. Platforms:
  Website, iOS, Android, Backend.
- **NFR-NTF-03 — Scale:** the design supports 10,000 accounts, 1,000 notifications per account and
  10 registered devices per account without a scan of the whole table for a list page; measured by
  the query plan and a seeded load test. Platforms: Backend.
- **NFR-NTF-04 — Reliability of the inbox:** creating a notification and removing the notifications
  of a deleted target are atomic with the producer's write; a failed push never removes or changes
  a notification; a retry never duplicates one. Measured by backend tests with a failing push
  sender and two overlapping job runs. Platforms: Backend.
- **NFR-NTF-05 — Security:** every inbox, read-state and settings operation requires a valid
  session and reads the account from it; no operation accepts an account id from the caller; another
  account's notification is indistinguishable from a missing one; a push address never appears in a
  URL or a log. Measured by backend tests and a route audit. Platforms: Backend.
- **NFR-NTF-06 — Retention:** reading a notification never deletes it; a notification is removed
  only with its target or its account. There is no time-based deletion in v1 (Q-2 confirmed
  2026-12-09). Measured by backend tests. Platforms: Backend.
- **NFR-NTF-07 — Observability:** the backend counts created notifications, push attempts by
  result (sent, failed, invalid address, skipped) and their latency, and can show how many
  notifications are overdue for delivery; no counter carries personal text. Measured by metrics
  tests. Platforms: Backend.

### 3.5 Data requirements

| Data item | Meaning | Owned by | Retention / deletion | Private or public |
|---|---|---|---|---|
| Notification | One message: type, text, target and the date it is about, creation time | The user's account on the server | Until its target or the account is deleted; no age-based deletion in v1 (Q-2 confirmed 2026-12-09) | Private |
| Read state | When the user read a notification, or unread | The user's account | With the notification | Private |
| Account push switch | Push on/off for the whole account | The user's account | Until changed or the account is deleted | Private |
| Device push address | The address FCM uses for one app install | The user's account, per signed-in device | Removed at sign-out, when FCM reports it invalid, or with the account | Private |
| Device push permission | Whether the operating system allows push | The device only | The device's own settings | Private to the device; the server never reads it |
| Push delivery result | Sent / failed / skipped, for operations | The backend | Short-lived operational logs and counters, no personal text | Internal |

### 3.6 Platform variance

Intentional differences between platforms. Anything not listed here must behave identically.

| ID | Platforms | Difference | Reason |
|---|---|---|---|
| FR-NTF-004 | iOS, Android only | Notifications also arrive as push; the website shows the list only | The website has no push (ADR-0001) |
| FR-NTF-006 | iOS, Android only | A device permission prompt and a hint to open the device Settings; the website has no such permission | The permission belongs to the mobile operating system |
| FR-NTF-007 | iOS, Android only | Sign-out removes the device registration; the website has no registration | The website has no push |
| FR-NTF-001 | All | Where the list is reached from follows each platform's main navigation; the list content and order are identical | Each platform owns its navigation (memorial §3.6 has the same pattern) |

### 3.7 Software system attributes

- **Reliability:** the inbox is the durable record; a lost push degrades to "seen next time the app
  opens" (ADR-0001). Creating a reminder and removing a deleted entry's reminders are atomic with
  the producer's write.
- **Availability:** when the server is unreachable the list shows the load error and no stale data
  as current; a push that arrives while the app is closed is shown by the operating system.
- **Correctness of duplication:** one notification per producer event, enforced by the event
  identity, not by timing (BR-NTF-06).
- **Privacy and security:** NFR-NTF-01 and NFR-NTF-05; another account's notification is
  indistinguishable from a missing one (BR-NTF-01).
- **Maintainability:** a new notification type reuses the same inbox and push path (BR-NTF-09); a
  change to the push provider is confined to the backend's push adapter (ADR-0001).
- **Portability:** the target is a product object, not a web address, so each platform builds its
  own route (BR-NTF-08).

---

## 4. Verification & traceability

### 4.1 Verification approach

The only computational rule is which calendar month a notification belongs to; it is checked against
`rules/month-bucket.json` on the backend (the clients display the pages the server returns).
Functional requirements are verified by each platform's automated tests mapped to the scenarios
above. Push delivery, the permission-denied path and the device registration are also checked
manually on a physical iOS and Android device, because FCM and the operating system's permission
cannot be proven by a unit test.

### 4.2 Traceability matrix

Status per platform: `planned` · `in-progress` · `done` · `drift` (implemented differently — see
note) · `n/a` · `later`. Read on 2026-12-09 from each repo's `main`. This feature is new
everywhere; every in-scope row is `planned` except where noted.

| ID | Backend | Website | iOS | Android | Note |
|---|---|---|---|---|---|
| BR-NTF-01 | planned | planned | planned | planned | Inbox, list and read state are new on every platform |
| BR-NTF-02 | planned | planned | planned | planned | Push only on iOS/Android |
| BR-NTF-03 | planned | planned | planned | planned | Month pages and read state; Q-1/Q-2 confirmed 2026-12-09 |
| BR-NTF-04 | planned | planned | planned | planned | One account switch, push only |
| BR-NTF-05 | planned | planned | planned | planned | Relationship-only push; name inside the app |
| BR-NTF-06 | planned | n/a | n/a | n/a | Producer identity; backend only |
| BR-NTF-07 | planned | n/a | planned | planned | Session-bound device address |
| BR-NTF-08 | planned | planned | planned | planned | Target + deleted-target path |
| BR-NTF-09 | planned | planned | planned | planned | v1 has only `memorial_reminder` |
| BR-NTF-10 | planned | n/a | n/a | n/a | Reuses memorial vectors |
| FR-NTF-001 | planned | planned | planned | planned | 5 scenarios |
| FR-NTF-002 | planned | planned | planned | planned | 4 scenarios; Q-1/Q-3 confirmed 2026-12-09 |
| FR-NTF-003 | planned | planned | planned | planned | 2 scenarios |
| FR-NTF-004 | planned | n/a | planned | planned | 4 scenarios; needs a Firebase project |
| FR-NTF-005 | planned | planned | planned | planned | 3 scenarios |
| FR-NTF-006 | n/a | n/a | planned | planned | 2 scenarios; device QA |
| FR-NTF-007 | planned | n/a | planned | planned | 2 scenarios |
| FR-NTF-008 | planned | n/a | n/a | n/a | 3 scenarios; the memorial job is Phase 10 |
| NFR-NTF-01 | planned | planned | planned | planned | Log and payload scan |
| NFR-NTF-02 | planned | planned | planned | planned | Load test + device check |
| NFR-NTF-03 | planned | n/a | n/a | n/a | Seeded load test |
| NFR-NTF-04 | planned | n/a | n/a | n/a | Failing sender + overlapping runs |
| NFR-NTF-05 | planned | n/a | n/a | n/a | Route audit + cross-account tests |
| NFR-NTF-06 | planned | n/a | n/a | n/a | Retention tests; Q-2 confirmed 2026-12-09 |
| NFR-NTF-07 | planned | n/a | n/a | n/a | Metrics test |

### 4.3 Test vectors

| File | Rule | Cases |
|---|---|---|
| `rules/month-bucket.json` | BR-NTF-03 (which calendar month a notification belongs to, in the account time zone) | 10 |

Who runs what: the backend runs `month-bucket`; the clients do not run it, because the server
returns the page and the month label. The memorial reminder timing and late-delivery cases stay in
`docs/product/memorial/rules/reminder-moment.json` and are run by the memorial job (BR-NTF-10);
this spec does not copy them.

---

## 5. Appendices

### Appendix A — Open questions

#### Open (unconfirmed)

None.

#### Decisions of 2026-12-09

| ID | Decision |
|---|---|
| Q-1 | Opening the notification list does not mark anything read; only opening one notification or "Đọc tất cả" does. |
| Q-2 | Read notifications are kept indefinitely in v1; only deleting the target or the account removes them. There is no time-based cleanup job; TD-2 tracks a future policy. |
| Q-3 | "Đọc tất cả" marks every unread notification of the account, including months not loaded. |

#### Open questions (resolved)

| Question | Resolution | Date |
|---|---|---|
| Lock-screen content: relationship only, or the relative's name? | Relationship and days left only; the name is visible inside the app (BR-NTF-05) | 2026-10-14 |
| Account-wide switch: does it turn off the inbox too? | No — push only; the notification list keeps receiving (BR-NTF-04) | 2026-10-14 |
| Which platforms show notifications? | In-app on website, iOS and Android; push on iOS and Android only (BR-NTF-02) | 2026-10-14 |
| Retention: kept until read, and beyond? | Kept after reading; the list loads one month at a time. The v1 age horizon is in the 2026-12-09 decisions (Q-2) | 2026-10-14 |
| Push provider? | FCM; the owner registers the Firebase project (A-1) | 2026-10-14 |
| Sign-out on a shared device? | Stop push to that device; other devices keep receiving (BR-NTF-07) | 2026-10-14 |
| Deleted memorial entry: do its reminders remain? | No — they are removed with the entry (BR-NTF-08, memorial BR-MEM-12) | 2026-10-14 |

### Appendix B — Contract handoff (backend)

For the Tech Lead writing `docs/specs/api/openapi.yaml`; the product does not dictate the shape.

1. **List the inbox.** Newest first; one calendar month of the account time zone per load; a
   lookahead for older months; an unread count; mark one and mark all read; remove a device
   registration. Every operation needs the signed-in account and must not accept an account id from
   the caller.
2. **Push registration.** The app registers its push address after sign-in and when the address
   changes, and removes it at sign-out. The address is per app install, not per account; a shared
   device that signs in to another account must stop pushing to the first account.
3. **Account switch.** One on/off value for the whole account; it affects push only, never the
   inbox. The settings response is needed on every platform.
4. **Notification shape.** The list needs, per notification: an identity, a type, the text, the
   target (a product object, not a URL), the read moment or unread, and the creation moment. It does
   not need the device address or the producer's event identity.
5. **Errors.** The contract needs distinct codes for: not signed in; invalid input; an invalid page
   position; a notification that is not the caller's (the same answer as missing); too many
   requests. Push errors are internal and never reach the client.
6. **No contract change for sign-out.** The backend already revokes the session at sign-out; a
   device address bound to a revoked session must not receive push. The app removes the address
   explicitly, and the backend prunes it; the logout request does not need a new field.
