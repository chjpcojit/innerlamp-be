# Source: ../requirements.md v1.0
# Backend-observable behavior for the notification inbox, read state and account switch.
# Every scenario is an HTTP request/response or a stored row; push is covered in push.feature.

Feature: Notification inbox and read state

  # AC1
  # AC7
  # AC8
  Scenario: List only my notifications, newest first
    Given user A is signed in and owns notifications N1 and N2
    And user B owns notification N3
    When A requests the notification list
    Then the response is 200
    And the items contain N1 and N2 only
    And the items are ordered by created_at descending, then id descending
    And each item has id, type, title, body, target, target_date, read_at and created_at
    And no item has user_id, idempotency_key or a push address
    And the response has "Cache-Control: no-store"

  # AC2
  Scenario: First page starts at the newest month with data
    Given A has notifications in October and December 2026 only
    When A requests the notification list without a cursor
    Then the response contains the December 2026 notifications
    And data.month is "2026-12"
    And has_more is true

  # AC2
  Scenario: Empty inbox
    Given A has no notifications
    When A requests the notification list
    Then the response is 200
    And data.items is an empty list
    And data.month is null
    And data.has_more is false
    And data.next_cursor is null

  # AC3
  Scenario: A busy month continues on the next page
    Given A has 120 notifications in December 2026 and the limit is 50
    When A requests the notification list
    Then the response contains the 50 newest December notifications
    And data.month is "2026-12"
    And has_more is true
    When A requests the next page with next_cursor
    Then the response contains the next 50 December notifications
    And data.month is still "2026-12"
    And no notification is repeated

  # AC4
  Scenario: The page moves to the next older month
    Given A has notifications in November and December 2026
    And the December page is exhausted
    When A requests the next page with next_cursor
    Then the response contains November notifications
    And data.month is "2026-11"
    And has_more is false
    And data.next_cursor is null

  # AC4
  Scenario: An empty month is skipped
    Given A has notifications in September and December 2026 only
    When A requests the list and then the next page
    Then the second page is September
    And no empty page is returned

  # AC4
  Scenario: A month that became empty is skipped
    Given A has a cursor for November 2026
    And all November notifications were deleted
    And A has October notifications
    When A requests the page with the cursor
    Then the response contains October notifications
    And data.month is "2026-10"
    And no empty page is returned

  # AC5
  Scenario: Limit default and cap
    Given A has 150 notifications in one month
    When A requests the list without a limit
    Then 50 items are returned
    When A requests the list with limit 500
    Then 100 items are returned
    When A requests the list with limit 0
    Then the response is 400 INVALID_LIMIT
    And details.field is "limit"

  # AC6
  Scenario: Invalid cursor
    When A requests the list with cursor "not-a-cursor"
    Then the response is 400 INVALID_CURSOR
    And details.field is "cursor"
    And no notification is returned

  # AC8
  Scenario: No token
    When a request for the notification list has no access token
    Then the response is 401 UNAUTHORIZED
    And no notification is returned

  # AC9
  Scenario: Errors are not cached
    When A requests the list with an invalid cursor
    Then the response has "Cache-Control: no-store"

  # AC10
  Scenario: Two notifications at the same instant
    Given N1 and N2 have the same created_at
    When A pages through the list
    Then N1 and N2 appear once each
    And N1 and N2 are ordered by id descending

  # AC11
  Scenario: Month boundaries follow the account time zone
    Given the account time zone is "Asia/Ho_Chi_Minh"
    When the month-bucket vectors are run
    Then every case of "docs/product/notification/rules/month-bucket.json" passes

  # AC11
  Scenario: A daylight-saving month
    Given the account time zone is "America/Los_Angeles"
    When the month-bucket vectors are run
    Then the March, April, November and December cases pass

  # AC12
  Scenario: Read budget exceeded
    Given A has made 120 notification read requests in one minute
    When A makes one more list request
    Then the response is 429 RATE_LIMITED
    And "Retry-After" is present
    And no list is returned

  # AC13
  Scenario: Unread count across months
    Given A has 2 unread in December and 1 unread in November
    When A requests the unread count
    Then the response is 200 with unread_count 3

  # AC14
  Scenario: No unread
    Given A has no unread notification
    When A requests the unread count
    Then the response is 200 with unread_count 0

  # AC15
  # AC16
  Scenario: Mark one read, then again
    Given A has an unread notification N1
    When A marks N1 read
    Then the response is 200
    And read_at is a UTC timestamp
    When A marks N1 read again
    Then the response is 200
    And read_at is the same stored value

  # AC17
  Scenario: Missing, foreign and invalid ids look the same
    When A marks notification 999999 read
    Then the response is 404 NOTIFICATION_NOT_FOUND
    When A marks a notification of user B read
    Then the response is 404 NOTIFICATION_NOT_FOUND
    When A marks notification "abc" read
    Then the response is 404 NOTIFICATION_NOT_FOUND
    And no read_at changed

  # AC18
  Scenario: Mark all read covers every unread notification
    Given A has unread notifications in December and November
    And the client has loaded only the December page
    When A marks all read
    Then the response is 200 with updated equal to the total unread
    And the unread count is 0
    And every unread notification of A has read_at set, including November

  # AC19
  Scenario: Reading does not delete
    Given A read N1
    When A requests the list
    Then N1 is still returned
    And N1 has the same read_at
    And the item is in its original month

  # AC20
  Scenario: Opening the list does not mark read
    Given A has 3 unread notifications
    When A requests the list
    Then the unread count is still 3
    And all 3 still have read_at null

  # AC21
  Scenario: Read-state auth and budget
    When a read-state request has no access token
    Then the response is 401 UNAUTHORIZED
    And no read_at changed
    When A exceeds 60 read-state requests in one minute
    Then the response is 429 RATE_LIMITED
    And no read_at changed

  # AC22
  Scenario: The push switch defaults to on
    Given a new account A
    When A requests the notification settings
    Then the response is 200 with push_enabled true

  # AC23
  Scenario: Turn the push switch off and on
    Given A has push_enabled true
    When A sets push_enabled false
    Then the response is 200 with push_enabled false
    When A sets push_enabled false again
    Then the response is 200 with push_enabled false
    And one value is stored

  # AC24
  Scenario: Invalid settings body
    When A sends an empty settings body
    Then the response is 400 VALIDATION_ERROR
    And details.field is "push_enabled"
    When A sends push_enabled "yes"
    Then the response is 400 VALIDATION_ERROR
    And the stored value did not change

  # AC25
  Scenario: Push off keeps the inbox
    Given A has push_enabled false
    When a notification is created for A
    Then no push is sent to A's tokens
    And the notification is in A's list
    And the unread count includes it
    When A sets push_enabled true
    Then the next notification is pushed to A's active tokens

  # AC26
  Scenario: One switch for the account, not the device
    Given A has two devices
    When A turns push off on one device
    Then no device of A receives push
    And the operating system permission of each device is unchanged
