# TIDAL CLI

**Read-only Linux candidate.** Search the catalog, browse playlists and discover music from a terminal or shell pipeline. The normal executable can read TIDAL and store local credentials and selection rules. It cannot change playlists or collections. **Every future change requires a preview and explicit approval of its full proposal ID.** No release has been published.

[First search and CLI reference](CLI.md) · [Architecture and setup](Architecture.md) · [Browse the 130 use cases](use-cases/README.md) · [Build a workout playlist](use-cases/G-selection.feature) · [Review changes](use-cases/J-approval.feature)

For development, follow the [offline candidate checks](dev/T51.md). The Go fixtures run with temporary profiles, fake credentials and local recording servers.

## Available now

[Set up your app](CLI.md#first-search) with an unlocked Linux Secret Service. Enter the secret only at the hidden prompt. Register the exact callback for personal access. Search with app credentials before signing in.

```sh
tidal auth setup --client-id YOUR_CLIENT_ID --country MX --redirect http://127.0.0.1:8765/callback
tidal search track "Get Lucky" --artist "Daft Punk"
tidal auth login --access playlists.read,collection.read
tidal playlist list --scope owned --all
```

Use your own client ID and country. The [T52 evidence](dev/T52.md) covers one MX sample. Results, grants and metadata vary. The latest workout measurement retrieved 248 track occurrences. None supplied BPM, so all three timed sections were empty. Check coverage before choosing a tempo filter.

| Task | Current scope |
| --- | --- |
| Access | `auth setup`, interactive `auth login` with read grants, `auth status` and `auth logout`. |
| Catalog | Search tracks, artists, albums and playlists, including track ISRC lookup. Use `suggest`, ordered `show`, `artist releases` and `album tracks`. |
| Discovery | Use `similar` with a track, artist or album, `radio` with a track or artist and `recommend` with track seeds. With `recommendations.read`, use `mix list` and `mix tracks new-release`. |
| Playlists | `playlist list`, `playlist entries` and `playlist find`. Direct IDs and links use app access only. For personal entries use a unique name, for example `tidal playlist entries "name:Road Trip" --all`. |
| Analysis | All ten [playlist reports](CLI.md#command-reference), including coverage, duplicates, availability and alternatives. |
| Selection | Use `album:ID`, `playlist:ID` or `similar:TRACK_ID` for `--from` and `--exclude`. Sign in to save and rerun rules locally. |
| Local reports | `proposal list`, `proposal show` and `proposal reject`. |

For example, replace the sample IDs with a public playlist and a track from your search.

```sh
tidal analyze coverage p4 --fields duration,bpm,key
tidal select --from playlist:p4 --from similar:101 --count 10
```

Help describes the full interface. Unavailable operations return exit 1. These include other mix track selectors, playlist seeds for `recommend`, artist and favorites sources for `select`, collection commands, edits, approval and retry.

## Example workflow

**Fixture example.** The workout and full feature descriptions below include operations that remain disabled in this candidate.

You want an hour of music for the gym. The first ten minutes should ease you in, the next forty should stay between 130 and 145 BPM, and the last ten should slow down.

1. Choose favorites, a public workout playlist and songs similar to a few tracks you like as sources.
2. Inspect candidates by recording. Check the version, artist, length, tempo and availability in your region.
3. Count only songs confirmed streamable under the regional subscription rules, with known lengths. Set a duration and tempo range for each section. Exclude explicit songs and limit each artist to two appearances.
4. Review the ordered selection. If the main section has only 36 minutes of qualifying music, the CLI shows the four-minute gap and how many candidates lacked tempo data. You can change the sources or accept the shorter selection.
5. Preview creation of an unlisted playlist named **Gym**. Check its visibility, order, duration and skipped songs. Approve that exact proposal to create it, or discard it without changing TIDAL.
6. Open the returned TIDAL link or inspect the saved playlist by ID. The CLI reports whether the stored order matches the approved selection.

## What the CLI does

| Task | Behavior | Use cases |
| --- | --- | --- |
| Find music | Search tracks, artists, albums and public playlists. Resolve links and distinguish recordings. | [Search](use-cases/A-search.feature), [Tracks](use-cases/B-tracks.feature) |
| Discover music | Explore discographies, radio, similar music and personalized mixes. Combine recommendations from several seeds. | [Discovery](use-cases/C-discovery.feature) |
| Organize music | Browse owned and saved playlists, edit individual entries, merge lists and maintain favorites. | [Browse](use-cases/D-browse.feature), [Edit](use-cases/E-edit.feature), [Collection](use-cases/F-collection.feature) |
| Build a selection | Filter and order tracks from chosen sources. Assemble timed sections and reuse selection rules. | [Selection](use-cases/G-selection.feature) |
| Maintain playlists | Compare playlists, examine tempo and artist distribution, find duplicates and refresh selected tracks. | [Analysis](use-cases/H-analysis.feature), [Maintenance](use-cases/I-maintenance.feature) |
| Control changes | Inspect proposed changes, approve or reject them and verify the outcome. | [Approval](use-cases/J-approval.feature) |
| Work in a shell | Sign in, inspect permissions, select fields, pipe results and handle failures. | [Terminal](use-cases/K-terminal.feature) |

Playback, audio downloads, audio analysis and external metadata services are outside scope. The single Go executable targets Linux amd64.

## How the CLI treats music

- **Track.** A TIDAL track ID selects one catalog entry. Titles can coincide. An ISRC is a recording identifier that can connect different releases. A shared ISRC warrants review before merging entries.
- **Playlist entry.** Each appearance of a track has its own place in the playlist. A position helps the user select an occurrence. The CLI resolves it to the entry's item ID before moving or removing it. It preserves unselected entries, including videos and unavailable items.
- **Collection.** Saving a playlist adds a reference to it. Duplicating one creates a separate playlist. Removing a saved reference leaves the source intact.
- **Selection.** A temporary ordered list assembled from explicit sources. It carries the source of each candidate, the filters applied and any shortfall. Saving selection rules lets the user recompute the list later. Saving a playlist requires approval.
- **Proposal.** A reviewable change tied to one account, its targets, the state reviewed and the exact operations to apply. A proposal can span several API requests.

### Track details and filtering

Show the track ID, title, version, artists, album, release date, duration, explicit flag, popularity, ISRC, quality tags, regional availability and TIDAL link where available. Include BPM, key, scale and mood tags when supplied. Keep unknown values distinct from zero, false and unavailable.

The CLI applies tempo and other musical constraints to retrieved candidates. It reports which sources it examined and whether retrieval was complete. A strict BPM range includes both endpoints, excludes unknown tempos and uses the supplied value without doubling, halving or rounding it. Show counts for missing and out-of-range values separately.

Proposed defaults are to skip repeated track IDs when building a selection, preserve intentional repeats when copying a playlist, and show possible alternate recordings separately. Never silently substitute a different recording. For selection, exclude unavailable and unknown streaming rights separately. Show exact results within the [search budget](CLI.md#building-selections) or stop and ask for a smaller pool. Never report a computational limit as a shortage of music. An edit that would insert a track without confirmed regional streaming rights stops before preview. A replacement inserts and verifies the new copy before removing the old one.

## Preview, approval and verification

These rules apply to single edits, bulk operations and favorites, including commands run in scripts.

1. **Resolve.** Identify the account and targets. Resolve ambiguous names and repeated entries before proposing changes. Stop if the target cannot be identified safely or required data is incomplete.
2. **Preview.** Show the target, visibility, changes in order, additions, removals, skipped entries and resulting counts and duration where relevant. Preparing the proposal performs no remote writes.
3. **Decide.** Accept explicit approval of that proposal in the terminal or by proposal ID in a separate invocation. Rejection or missing approval leaves TIDAL unchanged. Editing the proposal requires a new preview.
4. **Apply.** Recheck the account, permissions and relevant target state. If the reviewed state changed, stop and show the conflict. Run one request at a time within the [edit limits](CLI.md#editing-playlists). Apply the concrete entries and order already reviewed. Do not rerun recommendations, searches or shuffles on approval.
5. **Verify.** Read back the affected state. Distinguish verified changes, failed operations, uncertain outcomes and work still pending. Stop on the first problem. Inspect uncertain writes before further changes. Never resend an attempted request. [Retry](CLI.md#approval-and-recovery) can continue from a verified checkpoint or check an uncertain outcome without writing. A changed proposal requires fresh approval.

Multiple requests can partially succeed. Rechecking before a write reduces conflicts but cannot exclude concurrent edits during a write. Never report success for an unverified outcome or automatically undo unrelated changes.

## Terminal and access

Default output is readable text. JSON output carries stable resource IDs, typed values, missing data and pagination information. Keep diagnostics and progress off the data stream. A successful empty search is distinct from an error. Use a nonzero exit status for failures, conflicts and incomplete writes.

Each operator registers a personal app and runs [local setup](CLI.md#first-search). Catalog reads use client credentials even after login. Use [TIDAL authorization](https://developer.tidal.com/documentation/api-sdk/api-sdk-authorization) with authorization code and PKCE for personal data. Request only the permissions needed for the selected operations. Protect credentials, keep tokens out of output, and clear personal credentials and pending account proposals at logout. Inspect outstanding write reports before logout. The local app registration remains available for catalog searches.

## API feasibility

The [TIDAL Web API](https://tidal-music.github.io/tidal-api-reference/) publishes both public and restricted operations. The table reflects third-party operations in [OpenAPI version 2026.12.22.1](https://tidal-music.github.io/tidal-api-reference/tidal-api-oas.json), checked on 2026-12-25. The linked schema changes over time. See [T52](dev/T52.md) for observed access, data coverage and limits.

| Need | API support and limits |
| --- | --- |
| Catalog | Use `searchResults` with `filter[query]`, `searchSuggestions`, `tracks`, `artists` and `albums`. Retrieve related resources explicitly and follow pagination. Track queries support IDs and ISRCs. Offer available same-ISRC candidates for review. The direct track replacement endpoint is internal. There is no documented catalog-wide BPM filter. |
| Discovery | Use `similarTracks`, `similarArtists`, `similarAlbums`, track and artist radio, and daily, discovery and new-release mixes. The CLI combines complete similar-track lists in seed order before paging. The separate `suggestedTracks` endpoint is internal. |
| Playlists | Use `playlists` filtered by owner `me` for owned lists and `userCollectionPlaylists` for saved lists. Creation and visibility edits support public and unlisted. Unlisted playlists can be accessed by link. |
| Entries | Read ordered `playlists/{id}/relationships/items` pages. Add with POST, move with PATCH and remove with DELETE. Use `meta.itemId` for individual occurrences. Check repeats within an incoming batch as well as the destination. |
| Collection | Use the track, artist, album and playlist collection endpoints. Check grants for playlist and collection reads and writes. Check personal mix access separately. |
| Metadata limits | Check regional usage rules. BPM, key, scale and mood tags are optional. The public workflow does not depend on lyrics, detailed credits, genres, listening history or energy scores. |

### What still needs proof

Clean setup and a subset of reads passed on one test account. [Validation gates](Architecture.md#validation-gates) separate clean installation, user grants, regional coverage and offline limits from later approved tests on disposable targets. Keep each dependent path disabled until it passes. The workout check requires a real 10/40/10 selection, followed by an explicitly approved creation and a matching saved order. A correctly reported shortfall remains useful on any individual run.

[Go tests](Architecture.md#building-and-testing) exercise the linked scenarios by ID.
