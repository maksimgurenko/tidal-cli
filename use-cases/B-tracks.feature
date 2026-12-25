Feature: Inspect individual recordings

  Scenario: B01 Read a track's details
    Given a track has artist, album, tempo, key and availability data
    When I inspect its ID
    Then I see its identity, version, artists, album, release date, duration, BPM, key, scale and popularity
    And I see its explicit flag, ISRC, quality and mood tags, regional availability and link when supplied

  Scenario: B02 Compare versions
    Given search returns studio, live, remastered and extended recordings
    When I compare the results
    Then each keeps its own ID, version, album and duration

  Scenario: B03 Look up an ISRC
    Given one recording appears on two releases under the same ISRC
    When I search by that ISRC
    Then I see both matching catalog entries

  Scenario: B04 Inspect several tracks together
    Given I have three track IDs and one cannot be resolved
    When I request details for all three
    Then I can match two results and one unresolved entry to their respective inputs

  Scenario: B05 Handle missing tempo
    Given a track has no BPM value
    When I inspect the track
    Then its tempo is unknown and the rest of its details remain available

  Scenario: B06 Check regional availability
    Given a recording cannot stream in my region but another ID with its ISRC can
    When I inspect the recording
    Then I see the original restriction and the other ID separately as a same-ISRC candidate
    And the result retains the requested recording's ID
