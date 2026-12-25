Feature: Create and edit playlists

  # Every change below includes a preview and explicit approval as specified in J.

  Scenario: E01 Create an unlisted playlist
    Given I want a playlist named "Gym" with description "Intervals"
    When I preview and approve creation without choosing visibility
    Then I receive the new playlist ID and link with the requested name, description and unlisted visibility

  Scenario: E02 Edit playlist details
    Given I own a playlist with a description
    When I preview and approve a new name and description
    Then the updated details appear on the same playlist with its contents unchanged

  Scenario: E03 Change visibility
    Given I own an unlisted playlist
    When I preview and approve making it public
    Then its visibility becomes public
    And I can return it to unlisted with a separate reviewed change

  Scenario: E04 Append several songs
    Given a playlist contains A and B in order
    When I preview and approve adding C followed by D
    Then the order is A, B, C, D

  Scenario: E05 Insert at a position
    Given a playlist contains A, B, C
    When I preview and approve inserting X at position 2
    Then the order is A, X, B, C

  Scenario: E06 Remove several entries
    Given a playlist contains A, B, C, D
    When I preview and approve removing positions 2 and 4
    Then the remaining order is A, C

  Scenario: E07 Remove only the second copy
    Given a playlist contains A, B, A, C
    When I preview and approve removing the second A
    Then the order is A, B, C and the first A retains its entry ID

  Scenario: E08 Move a block
    Given a playlist contains A, B, C, D, E
    When I preview and approve moving C and D before A
    Then the order is C, D, A, B, E

  Scenario: E09 Replace a recording in place
    Given a playlist contains A, B, C
    When I preview and approve replacing B with X
    Then the order is A, X, C

  Scenario: E10 Sort a playlist
    Given I can sort by BPM, popularity, duration, artist, title or release date
    When I preview and approve ascending BPM for tracks at 140, 125 and 130 BPM
    Then the saved order is 125, 130, 140 BPM

  Scenario: E11 Save a shuffle
    Given the shuffled preview shows D, A, C, B
    When I approve that preview
    Then the saved order is exactly D, A, C, B

  Scenario: E12 Duplicate a playlist
    Given a source playlist contains A, B, A
    When I preview and approve duplicating it
    Then a separate playlist contains A, B, A in order
    And editing the copy leaves the original unchanged

  Scenario: E13 Merge playlists
    Given two playlists contain A, B and B, C respectively
    When I preview and approve merging them into a new list with exact duplicates skipped
    Then the new list contains A, B, C
    And both sources remain unchanged

  Scenario: E14 Copy selected songs
    Given another user's playlist contains A, B, C
    When I preview and approve copying A and C to my playlist
    Then my playlist gains A and C in that order and the source stays unchanged

  Scenario: E15 Delete a playlist
    Given I own two playlists named "Gym" with distinct IDs
    When I preview and approve deleting the first ID
    Then only the selected playlist is removed from my owned playlists

  Scenario: E16 Clear a playlist
    Given I own a populated playlist
    When I preview and approve clearing its entries
    Then the playlist is empty and retains its ID, name, visibility and description

  Scenario: E17 Reverse more than twenty entries
    Given 22 distinct entries in ascending order
    When I preview and approve a descending sort
    Then the preview numbers 21 moves starting with entry 1 to the end and entry 2 before 1
    And each move is sent and verified separately and the final order is 22 through 1

  Scenario: E18 Refuse plans beyond the supported size
    Given an edit would require 26 mutation requests or a temporary size of 101 entries
    When I request a preview
    Then the CLI reports the required size and limit with exit 4 and issues no proposal ID

  Scenario: E19 Refuse unsafe playlist insertions
    Given two requested additions have unavailable and unknown streaming rights respectively
    When I try to add them alongside an eligible track
    Then I see both offending inputs separately with exit 4 and no proposal or write
