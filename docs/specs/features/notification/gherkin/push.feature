# Source: ../requirements.md v1.0
# Backend-observable behavior for device push addresses, dispatch and the FCM driver.
# Producer writes are covered in producer.feature.

Feature: Push addresses and best-effort dispatch

  # AC27
  Scenario: Register a device after sign-in
    Given user A is signed in with session "s1"
    When A registers token "t1" for platform "ios"
    Then the response is 200 with registered true
    And one row stores t1 for A and session "s1"
    When A registers t1 again
    Then the response is 200
    And there is still one row for t1

  # AC28
  Scenario: A signed-out old account's token moves to the new account
    Given token "t1" is registered to user A
    And A's session is revoked
    When B registers token "t1" for platform "ios"
    Then token "t1" belongs to B
    And A no longer receives push through it

  # AC28b
  Scenario: An active account's token cannot be stolen
    Given token "t1" is registered to user A
    And A's session is active
    When B registers token "t1" for platform "ios"
    Then the response is 409 PUSH_TOKEN_CONFLICT
    And details.field is "token"
    And token "t1" still belongs to A

  # AC29
  Scenario: Invalid token registration
    When A registers a blank token
    Then the response is 400 VALIDATION_ERROR
    And details.field is "token"
    When A registers platform "web"
    Then the response is 400 VALIDATION_ERROR
    And details.field is "platform"
    When A registers a device_name longer than 128 characters
    Then the response is 400 VALIDATION_ERROR
    And details.field is "device_name"
    And no row is written

  # AC30
  Scenario: Token cap evicts the oldest
    Given A has 10 registered tokens
    And token "old" has the oldest last_seen_at
    When A registers token "new"
    Then A has 10 tokens
    And "old" is gone
    And "new" is present

  # AC31
  Scenario: Remove a token at sign-out
    Given A has token t1
    When A deletes t1
    Then the response is 200 with deleted true
    And t1 is gone
    When A deletes t1 again
    Then the response is 200 with deleted false
    And no other account's token is deleted

  # AC32
  Scenario: A revoked session receives no push
    Given token t1 is bound to session "s1" of A
    And A signs out, revoking "s1"
    When a notification for A is dispatched
    Then t1 is not selected
    And no push is sent to t1
    And the notification is still in A's inbox

  # AC32
  Scenario: A missed delete still stops push
    Given token t1 is bound to a revoked session of A
    And the client did not delete t1
    When a notification for A is dispatched
    Then t1 is not selected
    And the dispatcher prunes the row

  # AC33
  Scenario: Token routes need auth and a budget
    When a token request has no access token
    Then the response is 401 UNAUTHORIZED
    And no token is written
    When A exceeds 10 token requests in one minute
    Then the response is 429 RATE_LIMITED
    And no token is written

  # AC42
  Scenario: One push per active device
    Given A has push on and two tokens on active sessions
    And a committed notification N1 for A
    When N1 is dispatched
    Then two FCM messages are sent
    And each message has N1's title and body
    And each message has data notification_id, type, target_type, target_id and target_date

  # AC43
  Scenario: Account switch off skips every send
    Given A has push off and two active tokens
    And a committed notification N1 for A
    When N1 is dispatched
    Then no FCM message is sent
    And the result counts N1 as skipped
    And N1 is unchanged in the inbox

  # AC43
  Scenario: No active token
    Given A has push on but no token on an active session
    When a committed notification for A is dispatched
    Then no FCM message is sent
    And the result counts it as skipped
    And the notification is unchanged

  # AC44
  Scenario: One failing device does not stop the others
    Given A has two active tokens
    And FCM fails transiently for the first token
    When a notification is dispatched
    Then FCM is still called for the second token
    And the first failure is recorded
    And no error rolls back the notification

  # AC45
  Scenario: An invalid token is removed
    Given A has token t1 on an active session
    And FCM answers UNREGISTERED for t1
    When a notification is dispatched
    Then t1 is deleted
    And the other tokens are unaffected
    And the notification stays in the inbox

  # AC45
  Scenario: Token-attributed INVALID_ARGUMENT removes the token
    Given A has token t1
    And FCM answers INVALID_ARGUMENT with a token error code for t1
    When a notification is dispatched
    Then t1 is deleted

  # AC45/AC46
  Scenario: A payload INVALID_ARGUMENT or a bare 404 keeps the token
    Given A has token t1
    And FCM answers a payload INVALID_ARGUMENT or a bare 404 for t1
    When a notification is dispatched
    Then t1 is kept
    And the failure is logged with its error code

  # AC46
  Scenario: A transient failure keeps the token
    Given A has token t1
    And FCM answers 503 for t1
    When a notification is dispatched
    Then t1 is kept
    And the failure is logged with its error code
    And no retry is made in this run

  # AC47
  Scenario: Logs never carry personal text or a token
    Given A has a notification titled "Sổ giỗ" and body "Ngày mai là giỗ cha"
    When it is dispatched with a failing token
    Then no log line contains "Sổ giỗ", "Ngày mai là giỗ cha", "cha", the full token or the payload
    And the log line has notification_id, user_id, token_id, result and error_code

  # AC48
  Scenario: The payload comes from the stored text only
    Given a notification N1 for A with title and body that contain no name
    When N1 is dispatched
    Then the FCM title equals N1's title
    And the FCM body equals N1's body
    And the dispatcher did not read the memorial entry

  # AC49
  Scenario: Dispatching twice does not create a second inbox row
    Given a committed notification N1 for A
    When N1 is dispatched twice
    Then the inbox still has one row for N1
    And a second push may be sent, as documented for v1

  # AC50
  Scenario: The FCM driver uses HTTP v1
    Given push is enabled with project "demo"
    When a message is sent
    Then the request goes to "https://fcm.googleapis.com/v1/projects/demo/messages:send"
    And the body carries the token, title, body and data
    And no other package calls FCM directly

  # AC51
  Scenario: FCM uses the service identity
    Given push is enabled and Application Default Credentials are available
    When the driver connects
    Then it requests the "https://www.googleapis.com/auth/firebase.messaging" scope
    And it reads no service-account key file from config or the repository
    And no token or key is logged

  # AC52
  Scenario: Push enabled without credentials
    Given notification.push.enabled is true
    And the project id is empty
    When the service starts
    Then startup fails with a configuration error
    And the error names the missing key, not a secret value

  # AC52
  Scenario: Push disabled in development
    Given notification.push.enabled is false
    When the service starts
    Then startup succeeds with a no-op sender
    And one log line says push is off
    And the inbox routes work normally

  # AC53
  Scenario: FCM timeout
    Given notification.push.timeout is 5s
    And FCM does not answer within 5s
    When a message is sent
    Then the call is cancelled
    And it is classified as transient
    And it is not retried in this run
