# TIDAL CLI use cases

[General specification](../README.md) · 130 scenarios in 11 features

Use the scenario ID when discussing a behavior. Each Gherkin scenario describes a starting situation (**Given**), an action (**When**) and an observable result (**Then**). The examples use illustrative track IDs and one-based playlist positions. They describe expected behavior and have no executable step definitions yet.

**Every remote change follows [J — Preview and approval](J-approval.feature)**, including changes described in other features. A search, selection or preview never alters a playlist or collection.

## Find and explore music

| IDs | Feature | Scenarios |
| --- | --- | ---: |
| A01–A08 | [Search the TIDAL catalog](A-search.feature) | 8 |
| B01–B06 | [Inspect individual recordings](B-tracks.feature) | 6 |
| C01–C13 | [Discover related and personalized music](C-discovery.feature) | 13 |

## Organize playlists and favorites

| IDs | Feature | Scenarios |
| --- | --- | ---: |
| D01–D08 | [Browse playlists](D-browse.feature) | 8 |
| E01–E19 | [Create and edit playlists](E-edit.feature) | 19 |
| F01–F07 | [Manage favorites and saved items](F-collection.feature) | 7 |

## Build and maintain playlists

| IDs | Feature | Scenarios |
| --- | --- | ---: |
| G01–G18 | [Build a playlist from constraints](G-selection.feature) | 18 |
| H01–H08 | [Analyze and compare playlists](H-analysis.feature) | 8 |
| I01–I08 | [Clean up and refresh playlists](I-maintenance.feature) | 8 |

## Review changes and use the terminal

| IDs | Feature | Scenarios |
| --- | --- | ---: |
| J01–J19 | [Preview, approve and verify every remote change](J-approval.feature) | 19 |
| K01–K16 | [Use the CLI interactively and in shell pipelines](K-terminal.feature) | 16 |

## Walk through a task

- **Build a gym playlist.** Find another workout playlist (A06, D08), combine suggestions (C11), set workout sections (G03), inspect missing BPM and shortfalls (G13–G14), then preview and approve creation (E01, J01–J03).
- **Fix repeated tracks.** Find exact duplicates (I01), distinguish recordings (I02–I03), remove one occurrence (E07) and verify the saved result (J09).
- **Refresh a playlist from a script.** Read structured results (K06), protect entries and preview replacements (I06–I07), approve by proposal ID (K09) and handle conflicts or uncertain outcomes (J05, J07–J09).
