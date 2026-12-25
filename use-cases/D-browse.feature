Feature: Browse playlists

  Scenario: D01 List my playlists
    Given I have signed in and own several playlists
    When I list my playlists
    Then I see names, IDs, visibility, track counts and available durations

  Scenario: D02 Separate owned and saved playlists
    Given I own one playlist and saved another user's playlist
    When I filter by ownership
    Then I can list my own playlists separately from those I saved from other users

  Scenario: D03 Search the library by name
    Given my collection includes "Morning Gym", "Gym" and "Reading"
    When I search my playlists for "gym"
    Then I see "Morning Gym" and "Gym" with their distinct IDs

  Scenario: D04 Inspect ordered entries
    Given a playlist includes two copies of one track, a video and an unavailable entry
    When I inspect the playlist
    Then I see each returned occurrence in order with position, type, available details and any access limitation

  Scenario: D05 Read across page boundaries
    Given a playlist spans three pages with repeated tracks across pages
    When I request all entries
    Then I see one continuous sequence with the original order and repeats preserved
    And a failed page is reported as incomplete

  Scenario: D06 Find a song within a playlist
    Given a track occurs in positions 2 and 12
    When I search the playlist for that track
    Then I see both positions and the corresponding entry IDs where available

  Scenario: D07 Resolve ambiguous names
    Given two playlists are named "Gym"
    When I select "Gym" for editing by name
    Then I see both targets with IDs, owners and available sizes
    And the CLI requires an unambiguous choice before preparing an edit

  Scenario: D08 Explore another person's playlist
    Given I have a public playlist link from someone else
    When I inspect the playlist
    Then I see its available contents and my saved playlists remain unchanged
