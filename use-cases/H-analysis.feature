Feature: Analyze and compare playlists

  Scenario: H01 Summarize a playlist
    Given a playlist contains three four-minute tracks A, B, A by two different artists
    When I request a summary
    Then I see 12 minutes, three tracks, two artists and one repeated occurrence

  Scenario: H02 Measure tempo and coverage
    Given four tracks have BPM values 110, 120, 160 and unknown
    When I request tempo statistics
    Then I see minimum 110, median 120, mean 130 and maximum 160 BPM
    And coverage is three of four tracks

  Scenario: H03 Inspect pacing
    Given the tempos in playlist order are 110, unknown and 145 BPM
    When I inspect tempo by position
    Then I see all three positions in order with the gap visible

  Scenario: H04 Measure artist representation
    Given one artist performs three of four solo tracks
    When I request the artist breakdown
    Then that artist accounts for three tracks and 75 percent of the playlist

  Scenario: H05 Inspect release periods
    Given a playlist spans two decades and one track has no release date
    When I group tracks by release decade
    Then I see counts for each decade and a separate unknown count

  Scenario: H06 Compare two playlists
    Given the first playlist contains A, B, B and the second contains B, C
    When I compare them by distinct track IDs
    Then I see B shared, A only in the first and C only in the second
    And overlap is one shared ID out of three distinct IDs across both playlists

  Scenario: H07 Find frequently reused tracks
    Given A appears twice in one playlist and B appears once in each of two playlists
    When I rank tracks by the number of selected playlists containing them
    Then B ranks above A with two playlists versus one

  Scenario: H08 Check metadata completeness
    Given some tracks lack tempo, key or both
    When I request a completeness report for BPM and key
    Then I see missing fields per track and coverage per field
