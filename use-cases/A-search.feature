Feature: Search the TIDAL catalog

  Scenario: A01 Find a song by title
    Given several artists have a song called "Run"
    When I search tracks for "Run"
    Then I see ranked matches with track IDs, artists, albums and available version labels

  Scenario: A02 Narrow a search by artist
    Given two artists have recorded "Run"
    When I search for "Run" by the second artist
    Then the results identify recordings by that artist

  Scenario: A03 Complete a partial query
    Given I know only the start of an artist's name
    When I request suggestions for that prefix
    Then I see TIDAL's suggested completions and direct matches where available

  Scenario: A04 Distinguish artists with the same name
    Given two artists share a name
    When I search for that artist name
    Then I see separate artist IDs and links for the matches

  Scenario: A05 Compare album editions
    Given an album has standard and deluxe editions
    When I search for the album
    Then I see separate album IDs, artist names, edition labels and available release dates

  Scenario: A06 Find workout playlists
    Given public and editorial workout playlists match "gym techno"
    When I search playlists for "gym techno"
    Then I see matching playlists with IDs, types, owners and sizes where supplied

  Scenario: A07 Open a catalog resource directly
    Given I have a TIDAL track, artist, album or playlist link
    When I inspect the link or its equivalent typed ID
    Then I get the same resource without a name search

  Scenario: A08 Page through results
    Given a search has more than 20 matches
    When I request the first 20 and then the next page
    Then I can continue from the returned cursor without starting the search over
