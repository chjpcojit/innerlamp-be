# Source: ../requirements.md v1.0
# Backend-observable behavior for producers: the transaction-aware write, target deletion,
# and the memorial Phase 10 boundary. HTTP behavior is in inbox.feature and push.feature.

Feature: Producer write contract

  # AC34
  Scenario: Insert inside the caller's transaction
    Given a producer has an open transaction
    When it inserts a notification with a valid event key
    Then one row is inserted with the given user, type, title, body and target
    And the result has the new id and created true
    And the producer's transaction is still open
    And InsertTx did not commit or roll back

  # AC35
  Scenario: The same event inserts once
    Given a notification exists for user A with key "k1"
    When the producer inserts key "k1" again with a different body
    Then no second row is inserted
    And the result has the existing id and created false
    And the stored title, body, target and read_at are unchanged

  # AC36
  Scenario: The key is unique per user
    Given user A has key "k1"
    When user B inserts key "k1"
    Then each user has one row
    And neither row conflicts with the other

  # AC37
  Scenario: Invalid producer input
    When a producer inserts with a blank key
    Then the result is ErrInvalidNotification
    And no row is inserted
    When a producer inserts a body longer than 500 characters
    Then the result is ErrInvalidNotification
    And no row is inserted
    When a producer inserts a target_type without a target_id
    Then the result is ErrInvalidNotification
    And no row is inserted

  # AC38
  Scenario: A rollback leaves nothing
    Given a producer inserted a notification in a transaction
    When the producer rolls back
    Then the notification is not in the inbox
    And the unread count does not include it

  # AC39
  Scenario: InsertTx never sends a push
    Given a producer inserts a notification in a transaction
    Then no FCM message is sent before the transaction commits
    When the producer commits and calls dispatch
    Then the push is attempted after the commit

  # AC40
  Scenario: Delete a target's notifications in the caller's transaction
    Given user A has two reminders targeting memorial 7
    And one reminder targeting memorial 8
    When the producer deletes target "memorial" 7 in its transaction
    Then the two reminders for memorial 7 are gone
    And the reminder for memorial 8 stays
    When it deletes target "memorial" 7 again
    Then the count is 0 and no error is returned

  # AC41
  Scenario: Delete by target is account-scoped
    Given user A and user B each have a reminder targeting memorial 7
    When A deletes target "memorial" 7
    Then A's reminder is gone
    And B's reminder stays

  # AC54
  Scenario: The memorial job writes a relationship-only reminder
    Given a due entry for user A, memorial 7, anniversary 2026-11-23
    And the relationship is "cha" and the days left is 1
    When the job inserts the notification in its transaction
    Then the type is "memorial_reminder"
    And the target is "memorial" 7
    And the target_date is 2026-11-23
    And the idempotency key is "memorial:7:2026-11-23"
    And the title is "Sổ giỗ"
    And the body is "Ngày mai là giỗ cha"
    And neither title nor body contains the relative's name or note

  # AC54
  Scenario: The copy follows the days left at send time
    Given a due entry whose anniversary is today
    When the job inserts the reminder
    Then the body is "Hôm nay là giỗ {quan hệ}"
    Given a due entry three days before its anniversary
    When the job inserts the reminder
    Then the body is "Còn 3 ngày nữa là giỗ {quan hệ}"

  # AC55
  Scenario: A repeated anniversary is not pushed twice
    Given the reminder for memorial 7 and anniversary 2026-11-23 already exists
    When the job processes the same entry again
    Then created is false
    And no push is sent
    And the plan is still rolled forward

  # AC56
  Scenario: Push only after a successful commit
    Given the job inserted a new reminder and the transaction committed
    When the job calls dispatch
    Then the push is attempted with the new notification id
    When the transaction rolls back instead
    Then no dispatch is called
    And no push is sent

  # AC56
  Scenario: A failed push leaves the inbox and plan alone
    Given a committed reminder and a failing push sender
    When the job dispatches it
    Then the reminder is still in the inbox
    And the plan is unchanged
    And the failure is logged with ids only

  # AC57
  Scenario: Deleting a memorial removes its reminders in the same transaction
    Given memorial 7 has reminders in user A's inbox
    When A deletes memorial 7
    Then the memorial row and its reminders are gone together
    And no reminder for memorial 7 remains
    When the delete transaction fails
    Then the memorial and its reminders both stay
