Feature: Preview, approve and verify every remote change

  Scenario: J01 Preview before writing
    Given I have permission to change a playlist or collection
    When I request even a single change
    Then I receive a proposal and no remote write occurs

  Scenario: J02 Explain the change
    Given a proposal involves additions, removals, moves and skipped tracks
    When I inspect the preview
    Then I see the account, target ID, relevant metadata changes, entries affected, resulting order, count and duration

  Scenario: J03 Approve exactly what I saw
    Given I reviewed a proposal with specific tracks in a specific order
    When I explicitly approve it for the same account and unchanged target
    Then the CLI applies only the reviewed changes without rerunning selection or shuffling

  Scenario: J04 Reject or abandon a proposal
    Given I have an unapplied preview
    When I reject it or leave without approving
    Then the remote state remains unchanged
    And a rejected proposal cannot be applied

  Scenario: J05 Detect a stale preview
    Given the playlist order changed after my preview
    When I approve the earlier proposal
    Then the CLI reports a conflict before writing and requires a new preview

  Scenario: J06 Review repeated additions
    Given the destination contains A and I request A, B, B
    When I preview the addition with duplicate skipping enabled
    Then I see one new B, one existing A skipped and one repeated B skipped
    And an intentional repeat requires a preview showing that repeat

  Scenario: J07 Report partial failure
    Given a proposal was approved for three operations
    When the first succeeds and the second fails before the third starts
    Then the result separates the completed first operation, failed second and pending third
    And a definite refusal closes the ID with exit 7 and requires a new preview for remaining work

  Scenario: J08 Recover from a timeout
    Given TIDAL accepted an approved addition but the response was lost
    When I inspect the report and retry the proposal
    Then the CLI checks the stored state and avoids adding a second copy
    And if the outcome cannot be established safely it reports uncertainty

  Scenario: J09 Verify the saved state
    Given the service acknowledges an approved move
    When the CLI reads the playlist back
    Then the CLI marks the move verified only if the saved order matches the approved order
    And a mismatch reports the discrepancy and leaves the move unverified

  Scenario: J10 Explain a permissions failure
    Given I can read a playlist but lack permission to edit it
    When I request a change to that playlist
    Then the CLI explains the permission issue and offers to prepare a separate copy
    And no copy is created and the original remains unchanged

  Scenario: J11 Fail closed after a lost stale decision
    Given a check found changed order and committing the stale result failed
    When the original order returns and I restart
    Then neither approval nor retry can send under that ID
    And any previous attempt evidence remains available for inspection

  Scenario: J12 Detect edits behind a page boundary
    Given another editor swaps entries on page one after I read it
    When the second traversal disagrees with the first despite equal counts
    Then preflight stops without sending and a disagreeing verification cannot report success

  Scenario: J13 Preserve new occurrence identities across batches
    Given a batch inserted two intentional copies with fresh IDs x and y and both were verified
    When a restart and inspection precede retry and the second copy now has ID z
    Then the verified prefix no longer matches and no later batch is sent
    And I see the expected y and observed z even though the track ID is unchanged

  Scenario: J14 Close a partially applied batch
    Given one approved request adds A and B
    When readback confirms A and the response identifies B as skipped with NOT_FOUND
    Then exit 7 reports partial with change 1 verified and 2 failed
    And the ID remains listed until inspection and cannot send either change again

  Scenario: J15 Preserve uncertainty through expiry
    Given a creation may have been sent but the CLI stopped before recording a returned ID
    When I restart after the approval deadline and see a playlist with the requested name
    Then list and show retain the unverified creation and pending additions
    And retry returns exit 8 without sending and directs me to inspect owned playlists

  Scenario: J16 Distinguish missing access from revoked rights
    Given a pending proposal for an editable playlist
    When approval confirms that reviewed edit rights have been revoked
    Then exit 5 closes the ID even if rights return
    And missing sign-in before claim alone would give exit 3 and leave the ID pending

  Scenario: J17 Keep the old track if insertion fails
    Given I approved replacing B with X in A, B, C
    When insertion before B cannot be verified
    Then exit 8 leaves removal pending and no request removes B

  Scenario: J18 Retry only from a verified checkpoint
    Given the process stopped after verifying request 1 and before starting the next check
    When I inspect the report and retry within the hour with unchanged state
    Then only the unsent request 2 can be sent and the final result requires readback

  Scenario: J19 Reject ambiguous repeated omissions
    Given two identical additions were approved in one batch
    When one was omitted and the evidence cannot identify which change succeeded
    Then exit 8 reports both indexes unverified and no retry sends either copy
