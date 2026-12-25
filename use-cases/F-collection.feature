Feature: Manage favorites and saved items

  # Every collection change follows J, including saving a single item.

  Scenario: F01 List favorite tracks
    Given I have saved tracks across several pages
    When I list all my favorite tracks
    Then I see each saved track with its ID and available metadata

  Scenario: F02 Browse saved albums and artists
    Given my collection includes saved albums and artists
    When I list each type separately
    Then each result contains only items of the requested type

  Scenario: F03 Favorite a song
    Given a track is absent from my favorites
    When I preview and approve saving it
    Then the track appears in my favorites

  Scenario: F04 Remove a saved item
    Given a favorite track appears in two playlists
    When I preview and approve removing it from my favorites
    Then the track leaves my favorites and remains in both playlists

  Scenario: F05 Save a playlist
    Given I have opened a public playlist owned by another user
    When I preview and approve saving it
    Then my collection references the original playlist ID and its owner stays the same

  Scenario: F06 Check favorite status
    Given I saved a studio recording and left its live version unsaved
    When I check both track IDs
    Then only the studio recording is marked as saved

  Scenario: F07 Find a track across playlists
    Given one recording appears twice in "Gym" and once in "Road Trip"
    When I search my playlists by track ID
    Then I see both playlists with all three positions
    And any playlists that could not be inspected are identified separately
