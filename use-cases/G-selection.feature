Feature: Build a playlist from constraints

  # These scenarios produce a selection. Saving it to TIDAL follows J.

  Scenario: G01 Select songs by tempo
    Given my workout candidates have tempos of 129.9, 130, 138, 145 and 145.1 BPM
    When I filter to 130 through 145 BPM
    Then only 130, 138 and 145 BPM remain

  Scenario: G02 Target one hour
    Given I have twelve qualifying five-minute songs and a 60-minute target
    When I build the selection
    Then I see all twelve tracks and an achieved duration of 60 minutes

  Scenario: G03 Build a phased workout
    Given I have enough qualifying five-minute songs for each section
    When I request 10 minutes at 100–115 BPM, 40 at 130–145 and 10 at 90–105
    Then I see warm-up, workout and cooldown sections in that order
    And each section shows its duration and only songs within its range

  Scenario: G04 Increase the pace
    Given I have selected songs at 135, 115 and 125 BPM
    When I order the selection by increasing BPM
    Then the order is 115, 125, 135 BPM

  Scenario: G05 Match musical key and scale
    Given the candidates include C major, C minor and D minor
    When I filter to C minor
    Then only the C minor recording remains

  Scenario: G06 Filter by release year
    Given recordings are associated with releases in 1999, 2000, 2009 and 2010
    When I select releases from 2000 through 2009
    Then only those released in 2000 and 2009 remain

  Scenario: G07 Limit popularity
    Given the candidates have popularity scores of 0.2, 0.5 and 0.8
    When I set a maximum popularity of 0.5
    Then the tracks scored 0.2 and 0.5 remain

  Scenario: G08 Exclude explicit songs
    Given one candidate is flagged explicit and another is marked clean
    When I exclude explicit content
    Then only the clean candidate remains

  Scenario: G09 Limit repeated artists
    Given one artist has three qualifying solo tracks
    When I allow at most two songs per artist
    Then at most two of that artist's tracks appear

  Scenario: G10 Separate adjacent artists
    Given a selection contains three songs by artist A and one by artist B
    When I request no consecutive songs by the same artist
    Then the CLI separates the songs where possible and identifies the unavoidable adjacent pair

  Scenario: G11 Use familiar sources
    Given I choose favorites and two playlists as my only sources
    When I build a selection
    Then every selected song comes from at least one of the chosen sources

  Scenario: G12 Discover unfamiliar tracks
    Given my recommendations overlap with favorites and existing playlists
    When I exclude tracks in those sources
    Then no track ID from the excluded sources remains

  Scenario: G13 Report unknown tempo
    Given three tracks have 138 BPM, 150 BPM and missing BPM respectively
    When I apply a strict 130–145 BPM filter
    Then only the 138 BPM track qualifies
    And the report counts one missing tempo and one outside the range

  Scenario: G14 Explain a shortfall
    Given I request a 40-minute section with only 36 minutes of eligible songs
    When I build the section
    Then I see 36 minutes selected, a four-minute gap and counts excluded by each constraint
    And the CLI keeps the requested constraints unchanged

  Scenario: G15 Reuse selection rules
    Given I saved source choices, filters and ordering rules for "Gym"
    When I run those rules after the sources change
    Then the CLI produces a fresh selection from the current sources
    And any existing playlist remains unchanged until a new proposal is approved

  Scenario: G16 Count only regionally streamable time
    Given three four-minute tracks otherwise qualify and only one is confirmed streamable
    And one is unavailable and the other's regional permission is unknown
    When I target twelve minutes
    Then I see four minutes achieved, eight missing and one exclusion for each availability reason

  Scenario: G17 Maximize untimed count before spacing
    Given a duet by A and B precedes one solo each by A and B
    When I request two tracks with one appearance per artist and artist spacing
    Then I receive the two solos in source order

  Scenario: G18 Stop when optimality cannot be established
    Given selection exhausts its search budget without proving the best result
    When I request a selection and save its rules
    Then I get exit 1 and SELECTION_LIMIT with no saved rules, usable output or claimed shortfall
