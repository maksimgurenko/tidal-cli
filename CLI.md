# Using `tidal`

**Read-only candidate.** See [available commands and variants](README.md#available-now). The normal build supports setup, sign-in, catalog reads, discovery, playlist browsing and analysis. For selections use album, playlist or similar-track sources. Help describes the full interface. Disabled operations return exit 1 with `error[UNAVAILABLE]`. The examples below use sample data and include fixture-only workflows. Lines starting with `$` are shell commands.

**Explore freely. Review every change.** A playlist or collection command that would change TIDAL first shows a proposal. You can leave it pending, reject it or explicitly approve its ID. A successful preview means nothing has been written.

**Copy the full proposal ID.** Short labels such as `pr-41` stand in for full opaque IDs throughout these examples, including prompts and JSON. The CLI displays and requires the entire ID. It never accepts a prefix, even if unique.

[First search](#first-search) · [Help](#finding-commands) · [Command reference](#command-reference) · [Workout](#build-a-workout) · [Pipelines](#pipe-a-search-into-a-playlist) · [Repeated tracks](#remove-only-the-second-copy) · [Approval and recovery](#approval-and-recovery) · [Scripting](#scripting) · [Scenario index](#scenario-index)

## First search

This design assumes one operator with their own [TIDAL developer app](https://developer.tidal.com/documentation/api-sdk/api-sdk-manage-apps) and an unlocked Linux Secret Service. Register the app and copy its client ID. For personal access, register the same loopback callback you pass to setup, including its port and path. Omit the redirect for catalog-only setup.

```text
$ tidal auth setup --client-id YOUR_CLIENT_ID --country MX --redirect http://127.0.0.1:8765/callback
Client secret (hidden)
Catalog configured · MX
```

Use your uppercase ISO 3166-1 two-letter country code. Only enter the app secret at the hidden terminal prompt. No command reads it from flags, a pipe or a project file. Missing setup, missing callback for login or locked credentials give exit 3 with the missing step before any dependent request. A missing app configuration should suggest `tidal auth setup --help`. You can now search while signed out.

```text
$ tidal search track Run --artist "Ida Vale"
ID   TITLE  ARTISTS   ALBUM       VERSION   LENGTH
101  Run    Ida Vale  Daylight    Original  4:00
102  Run    Ida Vale  Night Hall  Live      4:00

$ tidal show track:101
Run (Original) · track:101
Ida Vale (artist:7) · Daylight (album:31) · 2024-06-14
4:00 · 138 BPM · C minor · popularity 0.8 · explicit no
ISRC USABC2400001 · quality Lossless · moods unknown
Available in MX · https://tidal.com/track/101

$ tidal show https://tidal.com/track/103 --fields id,title,artists,bpm
ID   TITLE  ARTISTS  BPM
103  Drift  Sola     unknown
```

Use the ID for the version you want. To browse personal playlists, sign in with read grants and confirm the account in your browser.

```text
$ tidal auth login --access playlists.read,collection.read
Complete sign-in in TIDAL.
Signed in as max (u1) · MX · user.read, playlists.read, collection.read
$ tidal playlist list --scope owned --name "Road Trip"
ID  NAME       OWNER  VISIBILITY  TRACKS  LENGTH
p8  Road Trip  max    unlisted    1       4:00
```

Use `tidal playlist entries "name:Road Trip" --all` to browse a uniquely named personal playlist. The [complete edit example](#remove-only-the-second-copy) requires the synthetic fixture.

## Finding commands

`tidal`, `tidal help` and `tidal --help` print root help. A group alone prints its help. `tidal help playlist add` and `tidal playlist add --help` print the same leaf help. Every help screen includes examples. Help is plain text on stdout, exits 0 and never requires sign-in or reads stdin.

```text
$ tidal --help
tidal — Find music and manage your TIDAL collection

Usage  tidal COMMAND [ARGUMENTS] [OPTIONS]

Explore
  search       Find a track, artist, album or public playlist
  suggest      Complete a search
  show         Inspect typed IDs or TIDAL links
  artist       Browse releases
  album        List tracks
  similar      Find related tracks, artists or albums
  radio        Open track or artist radio
  mix          Browse personal mixes
  recommend    Combine track or playlist seeds
  select       Build a selection from sources and constraints

Organize
  playlist     Browse, edit, clean up or refresh playlists
  collection   Browse favorites, check membership, save or remove
  analyze      Measure or compare playlists
  proposal     Review, approve, reject or recover a change
  auth         Configure the app, sign in, check access or sign out

Shared options
  --json        Return structured results without prompting
  --no-prompt   Never ask for input at the terminal
  -h, --help    Show help at this level

Examples
  tidal search track Run
  tidal show track:101
  tidal playlist --help
  tidal help playlist add

Every playlist or collection change needs a preview and explicit approval.
```

```text
$ tidal search --help
Usage  tidal search KIND QUERY [OPTIONS]
       tidal search track --isrc CODE [OPTIONS]

  track      Compare recordings, versions and lengths
  artist     Distinguish namesakes by ID and link
  album      Compare editions, artists and release dates
  playlist   Find public and editorial playlists by name

Options  [--limit N] [--cursor TOKEN] or --all
         --artist NAME (track title searches only)
         --fields LIST  --json  --no-prompt  -h, --help

Examples
  tidal search playlist "gym techno"
  tidal search track --help
```

```text
$ tidal search track --help
Usage  tidal search track QUERY [--artist NAME] [OPTIONS]
       tidal search track --isrc CODE [OPTIONS]

QUERY is one title or phrase. Quote spaces. Results are ranked.
  --artist NAME    Match a credited artist's full name
  --isrc CODE      List all releases of a recording instead of a title search
  --limit N        Page size (default 20)
  --cursor TOKEN   Continue the same search
  --all            Read every page (excludes --limit and --cursor)
  --fields LIST    Comma-separated track fields, e.g. id,title,artists,bpm
  --json           Structured output
  --no-prompt      Disable terminal prompts
  -h, --help       Show this help

Examples
  tidal search track Run --artist "Ida Vale"
  tidal search track --isrc USABC2400001
  tidal show track:101

Read only. No approval needed.
```

```text
$ tidal playlist --help
Usage  tidal playlist ACTION [ARGUMENTS] [OPTIONS]

Browse    list       entries     find
Edit      create     edit        add         remove      move
          replace    sort        shuffle     clear       delete
Copy      duplicate  merge       copy
Maintain  dedupe     refresh     rotate

Targets accept a playlist ID, TIDAL link or name:NAME.
Positions start at 1. All actions except Browse prepare proposals.
Shared options  --json  --no-prompt  -h, --help

Examples
  tidal playlist list --name Gym
  tidal playlist entries p8 --all
  tidal playlist add p8 101 102
  tidal playlist remove p7 --positions 3
  tidal help playlist add
```

```text
$ tidal playlist add --help
Usage  tidal playlist add TARGET (TRACK... | --stdin) [OPTIONS]

Append tracks in order. TARGET is a playlist ID, link or name:NAME.
TRACK is a track ID or link. Typed IDs such as track:101 also work.
  --stdin            Read one tidal JSON track result instead of arguments
  --at N             Insert before position N (1 = first, size + 1 = end)
  --duplicates MODE  skip (default) or keep, including repeats in this batch
  --json             Structured preview without prompting
  --no-prompt        Leave the preview pending
  -h, --help         Show this help

Examples
  tidal playlist add p8 101 102 --at 1
  tidal search track Run --json | tidal playlist add p8 --stdin

Preview only until you explicitly approve. Review the resulting order.
Use the full proposal ID before the 30-minute review deadline.
  tidal proposal show ID       Review a pending preview
  tidal proposal approve ID    Apply that exact preview
  tidal proposal reject ID     Discard it
```

Bad syntax never opens a prompt to guess a missing argument. Errors go to stderr. For example, each of these exits 2 with empty stdout.

```text
$ tidal playlst list
error[UNKNOWN_COMMAND] Unknown "playlst". Try tidal playlist --help.
$ tidal playlist add p8
error[MISSING_INPUT] Supply TRACK... or --stdin. See tidal help playlist add.
$ tidal search track Run --all --limit 5
error[OPTION_CONFLICT] Choose --all or --limit. See tidal help search track.
```

## Command reference

### Reading the syntax

Prepend `tidal` to each command in the reference. Lowercase words are literal. Uppercase words stand for values or option groups defined below. Brackets mean optional, `|` separates alternatives and `...` means one or more. A bracketed repeat such as `[--exclude SOURCE]...` means zero or more. Parentheses group choices.

Keep positional arguments in the order shown. Quote a multiword value as one shell argument. Put options after the command path and positional arguments, in any order. Use `--option VALUE`, including for values beginning with a dash. Use `--` before a dash-leading positional argument to end option parsing (place options before `--` in that case).

- Shared options are `--json`, `--no-prompt` and `-h` / `--help`. Other options belong only to the commands indicated. Unknown options, repeated options unless explicitly repeatable, empty required values and extra arguments are errors. Counts and positions are positive integers. Lists use commas without spaces.
- `REF` is a typed ID (`track:101`, `artist:7`, `album:31`, `playlist:p8`) or a TIDAL link such as `https://tidal.com/playlist/p8`. Accept HTTPS resource links on `tidal.com` and `listen.tidal.com` with optional `/browse` before the type. Ignore query and fragment. Quote links containing shell punctuation. A direct reference never searches by name.
- Where the kind is fixed, `T` (track), `P` (playlist), artist and album arguments also accept bare IDs. Treat IDs as opaque strings. Reject mismatched types. `P` also accepts `name:"Morning Gym"` for an exact name in owned and saved playlists. Match names without regard to case. Deduplicate matches by playlist ID. Zero or multiple targets stop the command before preview. For ambiguity, rerun with an ID.
- `PAGE` means `[--limit N] [--cursor TOKEN]` or `--all`. `FIELDS` means `[--fields LIST]`. Omit either for defaults. See [Scripting](#scripting). A command without `PAGE` returns its entire requested result unless it reports a failure.

For example, this ambiguous edit exits 4. All three diagnostic lines and the recovery hint go to stderr.

```text
$ tidal playlist delete name:Gym
error[AMBIGUOUS] "Gym" matches two playlists. Specify an ID.
  p7  Gym  max   4 entries
  p9  Gym  ren  28 entries
Inspect with tidal show playlist:p7 playlist:p9. Only the owner can delete a playlist.
```

### Account and access

```text
auth setup --client-id ID --country CC [--redirect URI]
auth login [--access LIST]
auth status
auth logout
```

`setup` stores app settings locally. Repeat it while signed out to change them. Only a literal HTTP loopback URI on 127.0.0.1 with a fixed port and path is supported. Setup and login require interactive terminals. With redirected streams, `--no-prompt` or `--json`, exit 3 with interactive instructions.

| Operation | Credentials and required access |
| --- | --- |
| Search, suggestions, ISRC, batch and public catalog details, similar, radio, public playlist links | App credentials. Use configured country signed out and the account country signed in. No user search grant needed. |
| Identity and personal operations | Authorization code with PKCE and `user.read` for identity. |
| Owned list and personal playlist reads | Add `playlists.read`. Playlist writes require both `playlists.read` and `playlists.write`. |
| Favorites, saved lists and membership | Add `collection.read`, plus `collection.write` for changes. Owned plus saved and name matching require both read grants. |
| Personal mixes | Add `recommendations.read`. |

Playlist links always use the app. For an unfamiliar playlist ID, the CLI requests its metadata with the app first. The normal build never switches an ID lookup to personal credentials. Fixtures also exercise a fallback on explicit playlist restriction, pending live evidence. A missing resource, generic denial or service failure stops the lookup. Known personal contexts such as owned lists and edit snapshots use personal access directly. Each traversal keeps the same credentials across pages.

The normal build rejects explicit write grant requests. It retains existing grants during same-account expansion. The full interface uses the union of permissions for combined actions. For example, the three-source workout through creation needs `tidal auth login --access collection.read,playlists.read,playlists.write`. Initial `login` requests identity plus the listed grants. Request both read and write for edits. Later login requests the union with existing grants. Check the returned account and effective grants before replacing the local session. Cancellation, missing grants or a different account leave the stored session and proposals untouched. Log out before switching accounts. Successful same-account login retains proposals and deadlines. Always recheck actual access at use.

When signed out, `auth status` prints “You're not logged in to TIDAL.” and exits successfully. With `--json`, the [session row](JSON.md#result-rows) has `signedIn` set to `false`, null identity fields and an empty grant list.

When signed in, `auth status` shows the account ID, display name, country and effective grants. It renews expired access when possible or shows the required sign-in command. Credentials never appear in results or diagnostics.

`logout` requires inspection of outstanding write reports first. It removes personal credentials, previews and journals. The app settings and secret remain for catalog use. Signing back in restores access to account-scoped rules but never restores an approval.

### Search, inspect and discover

```text
search track (QUERY [--artist NAME] | --isrc CODE) PAGE FIELDS
search (artist | album | playlist) QUERY PAGE FIELDS
suggest PREFIX PAGE
show REF... FIELDS
artist releases ARTIST PAGE FIELDS
album tracks ALBUM PAGE FIELDS
similar REF PAGE FIELDS
radio REF PAGE FIELDS
mix list PAGE
mix tracks (MIX_ID | daily | discovery | new-release) PAGE FIELDS
recommend REF... [--exclude-artist ARTIST]... PAGE FIELDS
```

- `search` keeps ranked entries separate, even for identical names or ISRCs. `--artist` matches the full name of any credited artist, ignoring case. `--isrc` replaces both the query and the artist filter. Artist results include IDs and links. Album results include IDs, artists, editions and release dates. Playlist hits include IDs, type, owner and size when known. `suggest` returns completions and direct matches with their kinds.
- `show` gives full details. For a playlist, it gives metadata and the command to list entries. Multiple inputs return one row per argument in order, including repeats. Each batch row carries `input` and `resolved`. Unresolved rows retain the input and reason. A mixed result is incomplete (exit 6). If none resolve, report the lookup error. Use fields common to all requested kinds. For an unavailable track, `show` and `analyze alternatives` look up the original ISRC with `search track --isrc`. List other confirmed available IDs with that exact ISRC in catalog order, once each, as candidates only. Never substitute automatically. Show why candidates are unknown if ISRC or lookup evidence is missing. A failed lookup reports incomplete coverage. A completed lookup with no matches gives an empty list.
- `artist releases` includes albums and singles. Use `album tracks` for release order. To rank an artist's tracks by popularity, use `tidal select --from artist:7 --order popularity:desc --count 2`.
- `similar` takes a track, artist or album and returns that kind with its seed. `radio` takes a track or artist and shows the station and its ordered entries. `mix list` gives IDs and kinds. `mix tracks` shows source mix, order and available release dates. If a kind names several mixes, choose an ID from the matches.
- `recommend` takes track and playlist references. Combine suggestions from each seed track, exclude the seeds, keep each suggested ID once and show all contributing seeds. For example, `tidal recommend track:101 track:102 --exclude-artist 7` excludes any credit for artist 7, including collaborations. Repeat `--exclude-artist` to exclude more. `tidal recommend playlist:p7` suggests tracks to extend the list without editing it.

Expand playlists in entry order and take distinct track seeds in argument order. Read all pages of `similarTracks` for each in turn. Exclude seeds and blocked artists, merge by first encounter and retain all contributing seeds in seed order **before** slicing output. If a source fails, report incomplete coverage (exit 6 with issues, no ranked rows or continuation). The cursor binds the inputs, expanded seed IDs, country, ordered IDs and seed credits by digest plus the next offset. Recompute on continuation and refuse changed results (exit 5). `refresh` uses this same full ranking and the first N distinct available recommendations, paired in original target order.

### Playlists and favorites

```text
playlist list [--scope owned|saved|all] [--name TEXT] PAGE FIELDS
playlist entries P [--track T] PAGE FIELDS
playlist find T [--scope owned|saved|all] FIELDS
collection list KIND PAGE FIELDS
collection check REF... FIELDS
collection save REF...
collection remove REF...
```

`KIND` is `track`, `artist`, `album` or `playlist`. `--scope` defaults to `all` (owned plus saved from others, once per playlist ID). `--name` matches a case-insensitive substring. Lists show ID, name, owner, visibility, counts and known duration. `entries` keeps every occurrence in playlist order, including videos and restricted or unknown items. `--track` keeps all matching positions. `find` scans the chosen playlists for the exact track ID, listing playlist, position and entry ID for every hit. Unreadable playlists are named separately and make the scan incomplete.

`collection list track --all` lists favorites. `check` reports `saved` per exact reference in argument order. `save` and `remove` preview membership changes, showing skipped repeats and items already in the requested state. Saving a playlist references its original ID and owner. Removing a saved reference leaves the source intact. Removing a favorite leaves playlist entries intact.

### Editing playlists

Every command in this group prepares a proposal. `DETAILS` means `[--description TEXT] [--visibility unlisted|public]`. New playlists default to an empty description and **unlisted** visibility (anyone with the link can open them). `DUP` means `[--duplicates skip|keep]`.

```text
playlist create NAME [T... | --stdin] DETAILS DUP
playlist edit P [--name NAME] DETAILS
playlist add P (T... | --stdin) [--at N] DUP
playlist remove P (--positions LIST | --entry ID)
playlist move P --positions LIST (--before N | --end)
playlist replace P (--position N | --entry ID) --with T
playlist sort P --order ORDER
playlist shuffle P
playlist duplicate P --name NAME DETAILS
playlist merge P P... --name NAME DETAILS DUP
playlist copy P --positions LIST --to P [--at N] DUP
playlist clear P
playlist delete P
```

- `create` without tracks creates an empty list after approval. `edit` requires at least one setting. Omitted settings and all entries stay intact. `--description ""` clears the description. `clear` explicitly removes **all** entries, retaining identity and metadata. `delete` removes the owned playlist itself.
- **Positions start at 1** in the original, unfiltered playlist, across all pages and item types. `--positions 2,4` selects both original occurrences together. Reject repeated or out-of-range positions. `--entry` selects one exact entry ID in this playlist. A track ID alone never selects an occurrence for removal. Stop if an affected occurrence cannot be identified safely.
- `add` and `copy` append by default. `--at N` inserts the whole batch before original position N, with length + 1 meaning append. `copy` takes selected tracks in source order. `move` takes entries in source order as one block. `--before` names an original position outside that block. `--end` moves it last. `replace` changes just the selected slot.
- `sort` and `shuffle` reorder tracks, leaving videos and inaccessible entries in place. `ORDER` is `bpm`, `popularity`, `duration`, `artist`, `title` or `release-date`, optionally followed by `:asc` (default) or `:desc`. Missing values go last in either direction. Ties keep their incoming order. Approving a shuffle saves the displayed order.
- `duplicate` creates an independent copy in source order with all repeats. Stop if a faithful copy is impossible. `merge` creates a new playlist in argument order, preserving order within each source. Originals stay unchanged. Identify any uncopyable entries in the merge or selected-copy preview.
- `DUP` defaults to `skip` by exact track ID. Check the destination and earlier inputs in the same batch. With 101 already present, adding `101 102 102` reports 101 already present, adds 102 once and skips the second 102 as repeated input. `keep` previews every occurrence, including intentional repeats. `replace` explicitly requests its replacement even if present elsewhere. Never merge by title or ISRC.

**Before preview** check every surviving playlist insertion, including copies, creation, replacement and rotation. Require confirmed streaming eligibility in the destination region. List offending inputs as unavailable or unknown and refuse the entire edit (exit 4). Recheck before sending. Existing restricted entries can still be addressed by entry ID. For replacement and each refresh pair, insert before the old occurrence, verify the new entry and only then remove the old one. If removal fails, inspect both copies. No automatic cleanup. Rotation appends verified additions before removing any entries.

**Edit limits.** Use one request per moved occurrence, including sorts and shuffles. Work from the end of the desired order toward the front, placing each movable entry before its successor or at the end, skipping steps already in place. For an explicit move only the selected entries move. Fixed positions in sorts and shuffles apply to the final order. Show intermediate moves and warn that a stop may leave a partial order. For example, reversing entries 1–22 moves 1 to the end, 2 before 1 and so on through 21 before 20. Entry 22 is then in place. This is 21 numbered moves in 21 requests.

Provisional ceilings are **100 entries per edited playlist** throughout, including temporary insertions, and **25 mutation requests per proposal**. Check the complete plan before issuing an ID. Over the limit, exit 4 with required sizes and suggest a smaller edit. No automatic splitting into approvals. These ceilings require [capacity checks](Architecture.md#validation-gates) and cannot guarantee completion within the hour.

### Building selections

```text
select --from SOURCE [--from SOURCE]... [FILTERS] [PLAN] [--save-rules NAME] FIELDS
select --rules NAME FIELDS

FILTERS  [--exclude SOURCE]... [--exclude-artist ARTIST]...
         [--key NOTE] [--scale major|minor] [--year MIN-MAX]
         [--max-popularity SCORE] [--clean] [--max-per-artist N]
         [--space-artists] [--duplicates skip|keep]
PLAN     [--order ORDER] [--bpm MIN-MAX] [--duration TIME | --count N]
      or [--order ORDER] --section LABEL:TIME:MIN-MAX [--section LABEL:TIME:MIN-MAX]...
```

- Repeat `--from` for the complete candidate pool. Use `favorites`, `playlist:p7`, `album:31`, `artist:7` (tracks from releases) or `similar:101` (similar tracks for this seed). `--exclude` accepts the same source forms and excludes matching track IDs across the whole pool. No implicit sources. Report each source, its coverage and each track's origins. Default to first occurrence per ID across sources, retaining all origins. `keep` allows source repeats.
- Only use tracks with current regional subscription streaming permission. Report unavailable and unknown separately, even without a time target. This measures catalog eligibility, with no playback or account entitlement guarantee.
- Apply filters together. Numeric bounds are inclusive. Reversed ranges are invalid. Compare supplied BPM without rounding, halving or doubling. Count unknown BPM separately from known values outside the range. Without a tempo constraint, unknown tempo is allowed.
- `--key C --scale minor` requires both. `--year 2000-2009` uses release year, `--max-popularity 0.5` accepts scores up to 0.5 on a 0–1 scale and `--clean` requires explicit to be false. `--exclude-artist` checks all credits, including collaborations. A missing required value never qualifies.
- Use source order unless `--order` specifies the same ordering as `playlist sort`. `--count` caps the result. `--duration` targets a positive whole number of minutes (`40m`) or seconds (`240s`) using whole tracks of known length. Omit both for all qualifying tracks.
- `--section` replaces global tempo, count and duration options. Repeat it with a unique single-word label, target and BPM range for each section. Results follow the requested section order, with sorting applied within sections. Each candidate occurrence can fill only one slot. Before reporting a gap, reconsider assignments across overlapping ranges so an earlier section cannot take tracks needed to meet all targets.
- Enforce all hard filters across sections and all credits. For timed work minimize the sum of absolute target errors, then compare absolute errors in section order, then shorter durations in that order. For untimed work maximize track count up to the cap, or overall if omitted. With credits A+B, A, B and one appearance per artist, choose the two solos.
- Break allocation ties by comparing the sorted candidate ranks in each section lexicographically in section order (shorter prefix first). Ranks follow the requested stable sort or original input order. Only then may `--space-artists` reorder within sections to minimize adjacent pairs sharing any artist, including across boundaries. Respect explicit sort order and stable ties. Break spacing ties by the same ranks in output order. Report remaining pairs. Never drop a song for spacing.
- Exact search has a shared limit of 1,000,000 visited states for assignment and spacing. If exhausted without proof, fail with `SELECTION_LIMIT` (exit 1), no selection, saved rule or usable pipe result. Suggest narrower sources or fewer constraints. A limit never means a musical shortfall.

- Show achieved time, gaps or excess, plus counts by exclusion reason for each section. Counts for independent filters can overlap. A shortfall with complete sources succeeds. Never relax filters. Incomplete sources give exit 6 and cannot feed an edit.
- `--save-rules Gym` names the sources, constraints and ordering for the active account. Choose a name unused on that account. `tidal select --rules Gym` uses only that account's rules and reevaluates them against current sources. It takes no selection overrides. Neither operation changes a playlist. Even a selection named Gym needs its own playlist preview.

For example, suppose four distinct five-minute tracks arrive at 100, 100, 115 and 115 BPM. With `--section warm:10m:100-115 --section cool:10m:90-105`, both 115s go to warm-up and both 100s to cooldown. Each section reaches ten minutes.

For the three-part routine in the [project overview](README.md), the cap of two applies across all three sections. After [granting access](#account-and-access), save the rules, then recompute and preview the exact returned rows.

```text
$ tidal select --from favorites --from playlist:p4 --from similar:101 --from similar:102 \
    --clean --max-per-artist 2 --section warm:10m:100-115 \
    --section workout:40m:130-145 --section cool:10m:90-105 --save-rules Gym
$ tidal select --rules Gym --json | tidal playlist create Gym --description Intervals --stdin
```

### Analysis and maintenance

```text
analyze summary P
analyze tempo P [--by-position]
analyze artists P
analyze releases P
analyze compare P P
analyze reuse P P...
analyze coverage P --fields LIST
analyze duplicates P [--by id|isrc]
analyze availability P
analyze alternatives P --position N

playlist dedupe P
playlist refresh P --count N [--protect LIST]
playlist rotate P (T... | --stdin) --max-size N [--protect LIST] DUP
```

Analysis only reads. Reports include source IDs and identify gaps in coverage.

| Report | What you see |
| --- | --- |
| `summary` | Duration, track occurrences, distinct artists, repeats beyond the first per ID and separate non-track counts. |
| `tempo` | Known BPM count over track count, minimum, median, mean and maximum of known tempos. `--by-position` shows the ordered sequence with gaps instead. |
| `artists` / `releases` | Occurrences and percent of tracks per credited artist (shares can sum above 100%), or counts by release decade including unknown. |
| `compare` / `reuse` | Shared and side-only track IDs with intersection over union, or tracks ranked by number of distinct input playlists containing each. Repeats within one list count once. |
| `coverage` | For requested track fields such as `bpm,key`, missing fields per occurrence and known counts per field. Here `--fields` chooses measurements. |
| `duplicates` | Default `id` groups exact repeats with positions, entry IDs and extra count. `isrc` lists possible matches across distinct IDs with a known shared ISRC. |
| `availability` / `alternatives` | Status by position (available, unavailable or unknown), or original and possible replacements side by side for one slot. Choose explicitly with `playlist replace`. |

The three maintenance actions preview changes. `dedupe` keeps the first occurrence of each exact track ID, preserving distinct versions. `refresh` pairs the first N eligible positions with N distinct, available recommendations from this playlist, excluding current IDs. Show each outgoing and incoming track. `rotate` appends supplied tracks and proposes removing the earliest eligible entries needed to stay at or below the size cap, counting all entries. For example, five new tracks at size 30 with `--max-size 30` require five removals.

For both operations `--protect 1,2` pins the specified original occurrences against removal or replacement. Videos and inaccessible items are ineligible. Other retained items keep relative order. If the requested count or cap cannot be met, explain the shortage and issue no proposal.

## Build a workout

In this example all six songs have confirmed streaming rights in MX. First inspect the candidates. Then pipe the ordered IDs and [selection report](#input-rules) into a creation preview. Even with `--fields id`, you can judge the shortfall before deciding.

```text
$ tidal playlist entries p4 --all --fields position,id,title,bpm
POSITION  ID   TITLE       BPM
1         104  Approach    129.9
2         101  Run         138
3         105  Step        130
4         106  Push        145
5         107  Overdrive   145.1
6         103  Drift       unknown

$ tidal select --from playlist:p4 --bpm 130-145 --duration 16m --order bpm --fields id --json |
    tidal playlist create Gym --description Intervals --stdin
Selection · playlist:p4 · 6 examined · complete
130–145 BPM · 2 outside range · 1 unknown BPM (103)
3 selected · 12:00 of 16:00 · short by 4:00
Preview pr-41 · max (u1) · create Gym · unlisted (accessible by link)
Description: Intervals · new playlist, ID assigned on creation
Changes · 1 create Gym · 2 add 105 · 3 add 101 · 4 add 106
Result · 0 → 3 tracks · 0:00 → 12:00 · 0 input tracks skipped
1  + 105  Step  130 BPM  4:00
2  + 101  Run   138 BPM  4:00
3  + 106  Push  145 BPM  4:00
Pending until 2026-12-25T16:30:00Z · no changes made. Review with tidal proposal show pr-41

$ tidal proposal approve pr-41
Verified pr-41 · created Gym (p10) · unlisted · 3 tracks · 12:00
Order verified: 105 101 106
https://tidal.com/playlist/p10
```

## Pipe a search into a playlist

`--stdin` accepts one complete `tidal` JSON track result. Here is the exact input for the studio and live recordings from the first search. Redirecting once lets you inspect the same rows you will submit.

```text
$ tidal search track Run --artist "Ida Vale" --fields id --json > runs.json
$ cat runs.json
{"status":"ok","kind":"track","data":[{"id":"101"},{"id":"102"}],"page":{"next":null,"complete":true}}
$ tidal playlist add p8 --stdin < runs.json
Preview pr-42 · max (u1) · add to Road Trip (p8) · unlisted
Changes · 1 add 101 · 2 add 102
Result · 1 → 3 tracks · 4:00 → 12:00 · 0 skipped
1    e81  103  Drift
2  +      101  Run (Original)
3  +      102  Run (Live)
Pending until 2026-12-25T16:30:00Z · no changes made. Review with tidal proposal show pr-42

$ tidal proposal approve pr-42
Verified pr-42 · Road Trip (p8) · 3 tracks · 12:00 · order 103 101 102
```

For a direct pipe use `tidal search track Run --artist "Ida Vale" --fields id --json | tidal playlist add p8 --stdin` **instead of** the file round trip. It previews the rows returned on that run. Neither form approves anything.

## Remove only the second copy

Track 101 appears twice. The second occurrence is at position **3**, with entry ID **e73**. Selecting position 2 would remove a different recording.

```text
$ tidal playlist entries p7 --track 101 --all --fields position,entryId,id,title
POSITION  ENTRYID  ID   TITLE
1         e71      101  Run
3         e73      101  Run

$ tidal playlist remove p7 --entry e73 --no-prompt
Preview pr-43 · max (u1) · remove from Gym (p7) · unlisted
Change 1 · remove position 3 · e73 · 101 Run (Original)
Result · 4 → 3 tracks · 16:00 → 12:00 · 0 skipped
1  e71  101  Run (Original)
2  e72  102  Run (Live)
3  e74  103  Drift
Pending until 2026-12-25T16:30:00Z · no changes made. Review with tidal proposal show pr-43

$ tidal proposal approve pr-43
Verified pr-43 · Gym (p7) · 3 tracks · 12:00 · order e71 e72 e74
```

`tidal playlist remove p7 --positions 3` would target the same entry in the original order. It would make a new preview. Do not run both edits.

## Approval and recovery

```text
proposal list
proposal show ID
proposal approve ID
proposal reject ID
proposal retry ID
```

**Preview.** Resolve the account, access, targets and affected entries first. An ambiguous target, missing permission or incomplete required read stops the edit. For a read-only playlist, show the missing permission and offer a command such as `tidal playlist duplicate p9 --name "My Gym"`. Nothing is copied automatically.

Every actionable preview has its own ID. It shows account, target ID (or proposed new name), visibility where relevant, metadata changes, ordered operations and skipped inputs with reasons. Playlist edits show the resulting order, counts and duration before and after. Mark unknown lengths and partial totals. A deletion identifies the list and contents being lost. Collection previews show the exact membership changes. If all inputs are skipped or nothing would change, report the reasons and `unchanged` with no approvable ID.

Change numbers start at 1 and stay fixed. Number each creation, metadata request, deletion, added or removed entry, individual move and membership change, even within a batch. Replacement has two numbers, insertion then removal. Show request boundaries and the ordered changes they contain. Skips and reads get no numbers. Playlist positions are independent.

### Proposal states

`proposal list` shows all retained IDs for this account. `proposal show ID` returns the exact preview and recorded progress, without sending anything. Both include the full ID, state and applicable UTC deadline. They read local records for the active profile even when the remote token needs renewal. Approval consumes a pending ID once and replaces the 30-minute review deadline with one hour from approval. Never start a send at or after the applicable deadline. Neither inspection nor retry extends it.

| State | Trigger and original outcome | What can happen next |
| --- | --- | --- |
| `pending` | Preview (0), prompt cancelled (130) or failure before claiming | Approve once or reject before expiry. |
| `recoverable` | Stopped between fully verified requests with work left (7) | Inspect, then explicitly retry only never-attempted requests within the hour. |
| `rejected`, `verified` | Rejection or complete verified result (0) | Closed. |
| `stale` | Confirmed change in state or reviewed rights (5 before any attempt, otherwise 7 for known progress) | Closed even if restored. |
| `stopped` | Interrupted or failed preflight after claim (1, 3 or 130 before attempts, 7 after known progress) | Closed. Check access or service and preview again. |
| `expired` | Deadline reached with work left (4 before attempts, 7 after known progress) | Closed. No renewal. |
| `failed`, `partial` | Definite refusal or known batch omission (7). Use `partial` if any change verified. | Closed, including temporary refusals. Inspect and preview outstanding work again. |
| `unverified` | Possible dispatch without conclusive evidence or readback mismatch (8), even after expiry | Closed to sends. Inspect and use retry solely for a read-only check. |

A crash has no guaranteed exit. On restart an interrupted check becomes `stopped`, a possible send becomes `unverified`. Preserve all attempted work through expiry. An interrupted application with attempted writes, a partial or failed write, or an uncertain application blocks new previews, approvals and retries for that account until you read its report with `proposal show ID`. This also applies before logout. List and show remain available for inspection. After inspection, check live state before planning further work. Inspection never proves an uncertain operation failed. Keep unresolved records until explicit logout. Remove other closed records after successful show, or after delivering an ordinary rejection, verified result or closure without attempts. If reporting fails retain the record. Missing IDs prove nothing about earlier results.

**Decide.** Only prompt after the full text preview when stdin, stdout and stderr are terminals and neither `--stdin` nor `--no-prompt` is present. `--json` also disables prompts. The prompt goes to stderr. Type the exact phrase shown, including the full opaque ID, to approve. Here `pr-44` stands in for that entire ID.

```text
$ tidal collection save track:101
Preview pr-44 · max (u1) · favorite tracks · 0 skipped
Change 1 · save 101 Run (Original) · not saved → saved
Pending until 2026-12-25T16:30:00Z
Type "approve pr-44" to apply, "reject" to discard, or Enter to leave pending: approve pr-44
Verified pr-44 · track:101 saved
```

`reject` discards the proposal. Enter, end of input or any unrecognized response leaves it pending without writing. A non-interactive preview always stops before approval. There is no automatic yes option. A script can request a preview and later submit the **specific ID explicitly approved by the reviewer**. Never pass a newly returned ID straight to approval.

`proposal approve ID` is itself the explicit decision and never prompts again. `proposal reject ID` closes a pending proposal permanently. To revise a change, reject the old preview and review a new ID.

Keep a copy of reports you need later. In a `proposal` command with an active session, a prefix, unknown ID, wrong-account ID or ID no longer usable for the requested action gives exit 4, empty stdout and `error[UNUSABLE_PROPOSAL]` on stderr. No writes occur on that lookup. A removed record cannot tell you whether an earlier attempt succeeded. Inspect the current playlist or collection before preparing further work.

**Interruptions.** Ctrl+C at the prompt leaves the ID pending. After claim it stops new sends. Before any possible dispatch exit 130, after known partial progress exit 7, and while a send may be outstanding exit 8. Preserve a completed verification. A busy profile fails immediately (`BUSY`, exit 1). A blocked inspection requirement gives exit 4 with the ID to show.

**Recheck.** At approval and before each write, check the same account, permissions, relevant membership, playlist details and entry order, allowing only the verified effects of earlier operations. For paged write checks and verification require two consecutive matching complete reads. Any disagreement stops the plan. This detects many concurrent changes but cannot guarantee a snapshot. Apply exactly the displayed operations. Never repeat a search, selection, recommendation or shuffle. A conflict permanently closes the ID even if the original conditions return. Inspect the current state and obtain a new preview and approval for remaining work. For example, if another editor moved e73 after the second-copy preview, approval would instead produce this diagnostic on stderr and exit 5 with empty stdout, before the first write.

```text
$ tidal proposal approve pr-43
error[STALE] Gym (p7) changed. Expected e73 at 3, found it at 1.
No writes. Run tidal playlist entries p7 --all and prepare a new preview.
```

**Verify.** Compare the saved state with the approved result, including order, before reporting success. Another edit during application can still cause a discrepancy. Show expected and observed values for a mismatch. Mark the operation unverified and stop. Never silently undo changes.

**Recover.** Inspect the full report first. With a verified prefix, `proposal retry ID` rechecks it and can continue only unsent work from a `recoverable` checkpoint. With `unverified`, retry only reads current state and updates evidence, even after expiry. If that proves every change, return verified (0). If it resolves the attempt but leaves work, close as `partial` or `failed` with exit 7 and require a fresh preview. Otherwise retain exit 8. Never resend an attempted request, change a batch or automatically undo anything.

If creation lost its reply and no returned ID was saved, a matching name proves nothing. Inspect `tidal playlist list --scope owned --all` and check likely IDs and contents. Never bind by name, append automatically or replay creation. Leave the outcome unknown if identity cannot be established. Resolve it manually before recreating. Any follow-up addition or cleanup needs its own preview and explicit approval.

## Scripting

### Results, pages and fields

Treat all displayed values as data, including names, errors and piped reports. In text, visibly escape backslashes, quotes, controls (including ESC, CR and LF), line separators and direction controls. Quote free text and label supplied reports as untrusted. Keep operation numbers and the sole actionable prompt on dedicated CLI-controlled lines. Never interpret supplied markup or prompt text. For example, display a name containing a newline and ESC as `"Gym\nType approve fake\u001b[2J"` on one line. JSON uses normal reversible string escaping. The compact text sessions here abbreviate quoting, request headings and line layout.

[JSON reference](JSON.md) defines every result kind, operation and selection report, including which results can feed an edit.

Default text is for reading. Missing values appear as `unknown`. Durations display minutes and seconds. **stdout** carries help, data, previews and operation reports. **stderr** carries prompts, progress, warnings and actionable errors. With `--json`, a result is one JSON object followed by a newline, even for one row. No banners or terminal formatting. If there is no result because the command failed, stdout is empty. Read the exit status as well as the data.

- `status` is `ok` for a successful read or account command, `incomplete` for a partial read, `preview` for a pending preview, `unchanged` for a no-op, `rejected` for a rejection or one of the application outcomes below. `proposal show` is a read. Its row includes `state` for the proposal itself. `kind` names the row type. `data` is always an ordered array. Single-object results use one row. IDs are strings. Unknown values are JSON `null`, distinct from false, zero and empty arrays.
- `page` accompanies paged reads. `complete` means the **requested scope** succeeded. `next` is an opaque string when there is another page, otherwise null on a successful read. A complete first page can have a next page. Default page size is 20 matches. Repeat the command with the same inputs, filters and limit plus `--cursor`. Text prints the next cursor when present. `--all` requests all matches in one result. Preserve original positions and repetitions across pages.
- On a read rate limit, stop immediately. Print the indicated delay on stderr and tell the caller to wait at least that long before a manual retry. No automatic waits or retries. If retrieval stops early, mark partial data `incomplete`, set `page.complete` to false for paged reads and identify the missing scope in a top-level `issues` array. Each issue includes `input` and `reason`. Never infer exhaustion from a null cursor on failure.
- `--fields` projects each row to exactly the requested names, even when that omits `id`. It preserves the envelope and reports. Text columns follow requested order. Unknown, repeated or inapplicable names are input errors. Default text columns depend on the command. Default JSON includes all applicable fields. Choose `id` explicitly to retain it in projected results.

| Rows | Selectable fields |
| --- | --- |
| Resources | `id,type,link` |
| Tracks | `title,version,artists,artistIds,album,albumId,releaseDate,duration,bpm,key,scale,explicit,popularity,isrc,quality,moods,region,availability,alternatives` |
| Artists / albums | Artist `name`. Album `title,artists,artistIds,edition,releaseDate`. |
| Playlists | `name,description,owner,ownerId,playlistType,visibility,trackCount,entryCount,duration` |
| Entries and playlist hits | Resource and track fields where applicable, plus `position,entryId,playlistId,accessLimitation`. `id` identifies the media. |
| Context | `input,resolved,reason` for batch lookups, `saved` for membership checks, `seeds` for related results, `stationId` for radio, `mixId` for mix tracks and `sources` for selections. |

`duration` is seconds. BPM, popularity, counts and positions are numbers. `explicit`, `saved` and `resolved` are booleans when known. `artists` is an array of names paired by order with `artistIds`. Tags, seeds, source references and alternative IDs are arrays. `availability` is `available`, `unavailable` or null. Dates use year-month-day when fully known.

Here the second command continues the search. The last command requests just three fields on a different recording.

```text
$ tidal search track Run --limit 1 --fields id,title,artists,bpm --json
{"status":"ok","kind":"track","data":[{"id":"101","title":"Run","artists":["Ida Vale"],"bpm":138}],"page":{"next":"nx7","complete":true}}
$ tidal search track Run --limit 1 --fields id,title,artists,bpm --cursor nx7 --json
{"status":"ok","kind":"track","data":[{"id":"102","title":"Run","artists":["Ida Vale"],"bpm":138}],"page":{"next":null,"complete":true}}
$ tidal show track:103 --fields title,artists,bpm --json
{"status":"ok","kind":"track","data":[{"title":"Drift","artists":["Sola"],"bpm":null}]}
```

### Input rules

Only `playlist create`, `playlist add` and `playlist rotate` consume track data with `--stdin`. They read through end of input before preparing anything. Supply one result with `status` equal to `ok`, `kind` equal to `track`, a nonempty `data` array and a nonempty string `id` per row. See the [producer table](JSON.md#result-rows), including track-only album, radio, mix and similar results. Playlist entry rows have kind `entry` and may include other media. Use `playlist copy` for positions.

Use exactly the rows in the supplied page, in array order, applying the visible duplicate policy. Never follow `page.next` on behalf of the sender. Use `--all` upstream to include later pages. Reject incomplete results, empty input, multiple documents, plain text, wrong kinds or missing IDs before creating a proposal. A valid empty search succeeds, but feeding zero rows to an edit is an input error. Stdin never supplies approval.

`select --json` includes a top-level `report` alongside `data` with source coverage, constraints, exclusions, section totals and gaps. `--fields` projects only the rows. Pass the whole result with `id` included in each row. Validate the report shape if present before preview. The receiving command displays the report separately from the destination changes and preserves it unchanged as top-level `report` in the JSON preview and `proposal show ID --json`. Only `data` supplies ordered track IDs. The report cannot add, substitute, reorder or restore missing IDs.

Each command applies its own duplicate option. Suppose a selection made with `--duplicates keep` supplies `101, 102, 102` and the destination already has 101. With the destination default of `skip`, the preview shows input 1 skipped as already present, input 2 proposed as change 1 and input 3 skipped as repeated input. The selection report still counts three selected tracks. The destination gains one on approval. To preview adding all three in order, also specify `--duplicates keep` on the receiving command.

### Exit status

| Exit | Meaning | stdout when using `--json` |
| ---: | --- | --- |
| 0 | Requested read or decision succeeded, including no matches, a pending preview or an explicitly rejected proposal | Result with the corresponding status. Only `verified` signals a successfully applied change. |
| 1 | Service, capacity, busy or local storage failure without usable results | Empty |
| 2 | Bad syntax, value, combination or stdin | Empty |
| 3 | Missing setup, credential access or permission without confirmed drift before any attempt | Empty |
| 4 | Missing or ambiguous target, unusable proposal ID (including expiry before the first write) or impossible requested edit | Empty |
| 5 | Confirmed drift (including lost reviewed rights) before the first attempt, or changed recommendation cursor | Empty |
| 6 | Incomplete standalone read, including a partially resolved batch | `incomplete` with available rows and `issues` |
| 7 | Application stopped after at least one write attempt, all attempted outcomes known and work outstanding | `failed` if none verified, `partial` if some verified |
| 8 | Uncertain outcome or verification mismatch | `unverified` with affected operations |
| 130 | Interrupted before possible dispatch | Empty, or the already displayed pending text preview |

A failed required read inside a preview or preflight produces no partial proposal (1 for service failure, 3 for missing access). Confirmed loss of reviewed rights takes precedence over missing access (5). An expired token or unexplained denial alone cannot establish drift. A conflicting pair of paged reads during preview gives exit 5 and no ID. If access fails before claim the proposal stays pending. After claim consult the [state table](#proposal-states).

For an active application or retry, count attempts across the whole proposal. After the first attempt, a conflict, lost access or deadline that stops further work gives exit 7 with a report, even if this retry sent nothing. Any unresolved attempt or verification mismatch takes precedence and gives exit 8. Failures include an `error[CODE]` diagnostic on stderr. A successful empty search has empty stderr in the absence of progress messages.

```text
$ tidal search track "No such title here" --json
{"status":"ok","kind":"track","data":[],"page":{"next":null,"complete":true}}
$ tidal search track Run --limit 0 --json
error[INVALID_VALUE] --limit must be a positive integer. See tidal help search track.
```

The first exits 0. The second exits 2 and only writes to stderr. The [conflict before the first write](#approval-and-recovery) exits 5 in either format.

### Handling a partial write

The preview below exits 0. Inspect `data[0].id` and the operations. Here `pr-45` stands in for the full ID. In playlist previews the same row also carries `before` and `after` with metadata, counts, duration and ordered entries. Piped selection reports remain [outside the rows](#input-rules).

```text
$ tidal collection save track:101 track:102 track:103 --json
{"status":"preview","kind":"proposal","data":[{"id":"pr-45","state":"pending","deadline":"2026-12-25T16:30:00Z","accountId":"u1","target":"collection","changes":[{"op":"save","ref":"track:101"},{"op":"save","ref":"track:102"},{"op":"save","ref":"track:103"}],"skipped":[]}]}
```

Suppose you approve at 16:05 UTC, five minutes after the preview. TIDAL saves the first favorite, refuses the second and the third is never attempted.

```text
$ tidal proposal approve pr-45 --json
{"status":"partial","kind":"proposal","data":[{"id":"pr-45","state":"partial","deadline":"2026-12-25T17:05:00Z","verified":[1],"failed":[2],"pending":[3],"unverified":[]}]}
```

Exit **7**. The refusal closes this ID. After inspection, preview only the outstanding favorites. The JSON above is stdout. The following diagnostic is stderr.

```text
error[PARTIAL] pr-45 stopped at operation 2 (track:102 refused). Inspect with tidal proposal show pr-45.
```

Each one-based index in the reviewed `changes` appears exactly once in the report, under `verified`, `failed` (known unsuccessful attempt), `pending` (never attempted) or `unverified`. If a batch result cannot be attributed to individual changes, the affected indexes are `unverified`. A verified creation also returns `id` and `link` under `created`.

If operation 1 verified but the deadline passed **before sending operation 2**, the same approval would instead return this report on stdout and exit **7**.

```json
{"status":"partial","kind":"proposal","data":[{"id":"pr-45","state":"expired","deadline":"2026-12-25T17:05:00Z","verified":[1],"failed":[],"pending":[2,3],"unverified":[]}]}
```

A conflict at the same point gives the same partition and exit 7 with `state` set to `stale`. In either case the ID is closed. The diagnostic on stderr explains the stop and directs you to inspect current membership before a fresh preview.

If operation 2 was sent and its result is still unknown, only 3 is pending. Exit **8**. After `proposal show`, retry can check membership but cannot send 2 or 3.

```json
{"status":"unverified","kind":"proposal","data":[{"id":"pr-45","state":"unverified","deadline":"2026-12-25T17:05:00Z","verified":[1],"failed":[],"pending":[3],"unverified":[2]}]}
```

For a **single batch** adding A and B, suppose readback verifies A and TIDAL explicitly skipped B as `NOT_FOUND`. Exit **7**. The whole ID closes. Inspect with `tidal proposal show pr-46`, then resolve B's availability before a new preview. If the omitted copy cannot be identified, mark all ambiguous indexes unverified and exit 8.

```json
{"status":"partial","kind":"proposal","data":[{"id":"pr-46","state":"partial","deadline":"2026-12-25T17:05:00Z","verified":[1],"failed":[2],"pending":[],"unverified":[]}]}
```

## Scenario index

The [130 scenarios](use-cases/README.md) apply across commands. In particular J applies to **every** playlist and collection change.

| Scenarios | Where to look |
| --- | --- |
| A01–A08 | `search` by kind, `suggest`, direct `show`, cursors |
| B01–B06 | Track details and batch `show`, `search track --isrc`, unknowns and alternatives |
| C01–C06 | `similar`, `artist releases`, `album tracks`, ranked `select`, `radio` |
| C07–C13 | `mix list`, `mix tracks`, combined `recommend` and paging with seed credits |
| D01–D08 | `playlist list`, `entries`, paging, direct links and name disambiguation |
| E01–E05 | `playlist create`, `edit`, `add` and `--at` |
| E06–E11 | `remove`, `move`, `replace`, `sort` and `shuffle` under `playlist` |
| E12–E19 | `playlist duplicate`, `merge`, `copy`, `delete` and `clear`, large reorders and edit limits |
| F01–F07 | `collection list/save/remove/check` and `playlist find` |
| G01–G05 | `select` tempo, duration, sections, order, key and scale |
| G06–G10 | Year, popularity, explicit content, artist limits and spacing |
| G11–G18 | Sources, exclusions, workout report, shortfalls and named rules, availability, count and capacity |
| H01–H08 | `analyze summary/tempo/artists/releases/compare/reuse/coverage` |
| I01–I05 | `analyze duplicates/availability/alternatives`, `playlist dedupe` and `replace` |
| I06–I08 | `playlist refresh`, `--protect` and `playlist rotate` |
| J01–J06 | Preview, exact approval, rejection, stale state and duplicate policy |
| J07–J19 | Partial report, retry, verification, permission errors, copy offer, restart and closure |
| K01–K04 | `auth login/status/logout` and renewal |
| K05–K09 | Text, JSON, fields, stdin and separate approval |
| K10–K16 | Exit status, rate limits and contextual help, setup, re-login, escaping and interruption |

**Product choices.** No unresolved scenario conflict found. G10 allows unavoidable adjacent artists, so spacing is a preference with reported exceptions. K08 preserves the exact input sequence for review, while J06 makes skipped duplicates visible. Choose `--duplicates keep` to propose adding every occurrence.
