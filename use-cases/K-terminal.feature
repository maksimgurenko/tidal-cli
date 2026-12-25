Feature: Use the CLI interactively and in shell pipelines

  Scenario: K01 Sign in
    Given I have no active TIDAL session
    When I start sign-in and grant access through TIDAL
    Then the CLI can perform the authorized operations without printing credentials

  Scenario: K02 Refresh authorization
    Given the access token has expired and the refresh grant is valid
    When I request my playlists
    Then the CLI refreshes authorization and returns my playlists

  Scenario: K03 Inspect account access
    Given I have signed in with read access only
    When I check authentication status
    Then I see the active account and granted permissions with credentials hidden

  Scenario: K04 Disconnect
    Given I have an active account and pending proposals
    When I log out
    Then local credentials and pending proposals for that account are removed
    And the next personal request requires sign-in

  Scenario: K05 Read results in a terminal
    Given I run a search in a terminal with default settings
    When the CLI displays matches
    Then I see a compact readable list with enough information to identify each recording

  Scenario: K06 Process JSON output
    Given I opt into JSON output
    When I request a page of tracks
    Then standard output contains parseable JSON with stable IDs, typed values and pagination information
    And progress and diagnostics stay off standard output
    And each command uses the documented kind and fields for its result

  Scenario: K07 Select result fields
    Given I need only title, artists and BPM
    When I request those fields
    Then each result contains only those fields with missing BPM represented explicitly

  Scenario: K08 Pipe results between commands
    Given a search produces structured track references
    When I pipe the results into a playlist addition
    Then I receive a preview for those exact track IDs in input order
    And piping input does not approve the change
    And a projected selection retains its report through preview and inspection without changing those IDs

  Scenario: K09 Approve in a separate invocation
    Given a script requests a change without interactive input
    When I inspect its non-interactive preview
    Then I receive a proposal ID that can be explicitly approved in another invocation
    And the request alone leaves TIDAL unchanged

  Scenario: K10 Distinguish failure from an empty result
    Given a successful query has no matches and another query fails
    When I compare their results
    Then the empty result succeeds and the failed query returns a nonzero exit status with an actionable error

  Scenario: K11 Handle rate limits
    Given TIDAL requests a delay while I retrieve a large playlist
    When the CLI receives the rate limit response
    Then it stops without automatic retry and reports the minimum wait before manual retry on stderr
    And if retrieval stops early it marks the result incomplete

  Scenario: K12 Get contextual help
    Given I need help with a command
    When I request help for that command
    Then I see accepted inputs, options, examples and any required approval step

  Scenario: K13 Start with a clean profile
    Given no previous app settings or credentials
    When I search before setup and then after configuring the app and country via the hidden secret prompt
    Then the first search exits 3 with setup guidance and the second uses catalog access without login
    And no output contains credentials

  Scenario: K14 Extend access without changing identity
    Given I have read access and a pending preview
    When I sign in again to add another grant
    Then the same account retains the old grants and the preview deadline
    And a different account or missing grant cannot replace the stored session

  Scenario: K15 Keep supplied text separate from decisions
    Given a name and piped report contain line breaks, terminal escapes, direction controls and a fake approval prompt
    When I preview and inspect the changes
    Then text escapes the supplied controls and every numbered operation stays visible
    And JSON preserves the string values and no supplied text approves a change

  Scenario: K16 Interrupt safely and fail fast on contention
    Given another command holds the local profile lock
    When I try to approve a pending proposal
    Then I get BUSY immediately with exit 1 and no write
    And cancelling an uncontended prompt leaves it pending with exit 130
    And cancelling after claim before dispatch closes it with exit 130
    And cancellation after possible dispatch without verification preserves uncertainty with exit 8
