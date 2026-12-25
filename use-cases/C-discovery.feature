Feature: Discover related and personalized music

  Scenario: C01 Discover similar tracks
    Given I have a track I like
    When I request 20 similar songs
    Then I see up to 20 matches from TIDAL's similar tracks with their IDs and seed

  Scenario: C02 Discover similar artists
    Given I have selected an artist
    When I request related artists
    Then I see TIDAL's similar artists with IDs I can inspect

  Scenario: C03 Discover similar albums
    Given I have selected an album
    When I request similar albums
    Then I see related albums and their artists

  Scenario: C04 Explore a discography
    Given an artist has albums and singles
    When I browse the artist's releases
    Then I can inspect each available release and its tracks

  Scenario: C05 Find popular songs
    Given I retrieved three tracks by an artist with popularity scores 0.4, 0.9 and 0.7
    When I request the two most popular from those tracks
    Then I see the 0.9 and 0.7 tracks in that order

  Scenario: C06 Explore radio
    Given a track or artist has a radio selection
    When I request its radio
    Then I can inspect the selection and its available entries

  Scenario: C07 Browse daily mixes
    Given my account has personalized daily mixes
    When I list them and open one
    Then I see the selected mix and its ordered contents

  Scenario: C08 Find discovery picks
    Given my account has a discovery mix
    When I request discovery picks
    Then I see its tracks identified by source mix

  Scenario: C09 Find new releases
    Given my account has a new-release mix
    When I inspect new releases
    Then I see that mix's tracks and available release dates

  Scenario: C10 Extend a playlist
    Given my gym playlist contains tracks A and B
    When I request recommendations based on the playlist
    Then I see combined suggestions seeded by its tracks with A and B excluded

  Scenario: C11 Combine several seeds
    Given two selected seeds both suggest track C
    When I combine their recommendations
    Then track C appears once with both seeds identified

  Scenario: C12 Exclude an artist
    Given an artist appears on solo and collaborative recommendations
    When I exclude that artist by ID
    Then neither the solo tracks nor the collaborations credited to that artist remain

  Scenario: C13 Aggregate credits before paging
    Given seed A suggests X then Y and seed B suggests Z then X on a later page
    When I request recommendations for A and B one result at a time
    Then X appears first with both seeds followed by Y and Z with no repeated X
    And changed rankings or credits invalidate the continuation with exit 5
