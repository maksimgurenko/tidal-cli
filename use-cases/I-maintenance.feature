Feature: Clean up and refresh playlists

  Scenario: I01 Find exact duplicates
    Given track A appears in positions 1, 4 and 9
    When I scan for duplicates
    Then I see one repeated track ID with all three positions and two extra occurrences

  Scenario: I02 Identify equivalent recordings
    Given two distinct track IDs share one ISRC
    When I compare recording identifiers
    Then I see a possible recording match separate from exact duplicate IDs

  Scenario: I03 Protect alternate versions
    Given a playlist includes original, live and remixed recordings with distinct IDs
    When I preview removal of exact duplicates
    Then the preview preserves the distinct versions

  Scenario: I04 Locate unavailable entries
    Given a playlist includes a region-restricted track and one of unknown availability
    When I check availability
    Then I see their positions and separate statuses for unavailable and unknown

  Scenario: I05 Review replacement candidates
    Given an unavailable track has a streamable same-ISRC candidate on another release
    When I request replacement options
    Then I can compare the original, alternative and affected position before deciding
    And the stored entry remains unchanged until approval

  Scenario: I06 Refresh part of a playlist
    Given a 50-track playlist has at least 10 eligible replacements
    When I request a refresh of 10 tracks
    Then the preview identifies 10 outgoing and 10 incoming tracks
    And the first 10 eligible slots use the first 10 distinct available results in recommendation order
    And each insertion is verified before its paired removal and the other 40 tracks retain their relative order

  Scenario: I07 Protect favorites during refresh
    Given I mark the first two entries as protected
    When I request a refresh
    Then the proposed removals and replacements exclude both protected entries

  Scenario: I08 Keep a fixed playlist size
    Given a playlist already contains 30 tracks
    When I request five additions while retaining a limit of 30
    Then the preview shows five proposed removals alongside five additions and a final count of 30
