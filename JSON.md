# JSON reference

[CLI and examples](CLI.md#scripting) · [Approval states](CLI.md#proposal-states)

Use the [CLI envelope](CLI.md#results-pages-and-fields) `{status,kind,data}`. Braces below list object fields, brackets denote ordered arrays and `?` marks a field present only when applicable. Use JSON null for unknown values. IDs, typed references, labels, flags expressed as enums, reasons and UTC timestamps are strings. Counts, positions, indexes, percentages, ratios and seconds are numbers. Use booleans for true/false flags. Include `page:{next,complete}` for PAGE commands and `issues:[{input,reason}]` on incomplete reads. Only rows are projected by output `--fields`. Use [resource fields and types](CLI.md#results-pages-and-fields) for full rows. Arrays of seeds use typed references. An unavailable track with no usable ISRC has null alternatives and a diagnostic. A completed search with no candidates yields [].

## Result rows

Every row in a result has the indicated kind. Use singular resource kinds `track`, `artist`, `album`, `playlist`. Only **track** results meeting the [input rules](CLI.md#input-rules) can be piped into an edit. Help, interactive setup and login have no JSON result.

| Commands | Kind | Row fields in addition to applicable resource fields | Edit input |
| --- | --- | --- | --- |
| search, collection list, playlist list | Requested resource kind | Playlist list uses playlist fields | Track only |
| show | Common resource kind or `resource` for mixed inputs | `input,resolved,reason` per argument, unresolved fields null. Resolved playlists include `entriesCommand` in the default output | Track only |
| artist releases | `album` | Album fields | No |
| album tracks, radio, mix tracks | `track` | Ordered tracks. Radio adds `stationId,seeds`, mix adds `mixId` | Yes |
| similar, recommend | Seed resource kind for similar, `track` for recommend | `seeds` array of typed references | Track only |
| select | `track` | `sources` array of source strings, plus top-level report below | Yes |
| suggest | `suggestion` | `text,ref` with null ref for a completion | No |
| mix list | `mix` | `id,mixType,name` with mixType daily, discovery or new-release | No |
| playlist entries, playlist find | `entry` | `playlistId,entryId,position,accessLimitation` plus original media fields | No |
| collection check | `membership` | `input,type,id,saved` | No |
| auth status, auth logout | `session` | `signedIn,accountId,name,region,grants` after the action. Signed out uses false, null identity fields and an empty grant array | No |
| Playlist and collection edits, proposal commands | `proposal` | See below | No |
| analyze | Report name | See below | No |

## Selection report

`report` is one object, preserved even on projected selections and through preview and show. Never trust it as authorization, identity or evidence of streamability. These fields are required.

| Field | Shape |
| --- | --- |
| `sources` | Array of `{source,excluded,examined,complete}` in input order including exclusion sources. Excluded and complete are booleans. |
| `constraints` | Effective rules keyed by CLI option without leading dashes. Repeatable options are arrays in input order. Use booleans for switches, numbers for numeric limits, seconds for duration and strings for ranges, order and other arguments. Include defaults. Omit unset options, source lists, rule names, presentation flags and section arguments. Sections are detailed below. |
| `selected` | Array aligned with data of `{section,origins:[{sourceIndex,position,entryId,seed}]}`. One-based section and source indexes, original one-based source position, missing entry, seed or position as null. |
| `sections` | Ordered array of `{label,bpmMin,bpmMax,target,achieved,partialDuration,gap,excess,selected,excluded}`. Use a single section with null label for global selection. BPM bounds are null when unconstrained. Target, gap and excess are seconds or null for untimed work. Achieved sums known lengths, partialDuration flags unknown lengths, selected counts occurrences. Gap and excess are nonnegative. |
| `excluded` within each section | Counts by reason. Use `duplicate,excludedSource,unavailable,unknownAvailability,unknownDuration,unknownBpm,outsideBpm,key,scale,year,maxPopularity,clean,excludeArtist,maxPerArtist`, zero where inapplicable. Count each candidate once per failed test. Test the cap against the final selection for otherwise eligible unassigned candidates. |
| `adjacent` | Array of `{left,right,artistIds}` for neighboring output positions sharing a credit. |

For example, one qualifying four-minute track in a five-minute selection gives a 60-second gap. Projecting `id` preserves the report.

```text
$ tidal select --from playlist:p4 --duration 5m --fields id --json
{"status":"ok","kind":"track","data":[{"id":"101"}],"report":{"sources":[{"source":"playlist:p4","excluded":false,"examined":1,"complete":true}],"constraints":{"duplicates":"skip","duration":300,"clean":false,"space-artists":false},"selected":[{"section":1,"origins":[{"sourceIndex":1,"position":1,"entryId":"e1","seed":null}]}],"sections":[{"label":null,"bpmMin":null,"bpmMax":null,"target":300,"achieved":240,"partialDuration":false,"gap":60,"excess":0,"selected":1,"excluded":{"duplicate":0,"excludedSource":0,"unavailable":0,"unknownAvailability":0,"unknownDuration":0,"unknownBpm":0,"outsideBpm":0,"key":0,"scale":0,"year":0,"maxPopularity":0,"clean":0,"excludeArtist":0,"maxPerArtist":0}}],"adjacent":[]}}
```

## Analysis

One row per report with `playlistId` except compare and reuse. Arrays preserve input order unless ranked. Unknown statistics use null.

| Kind | Fields |
| --- | --- |
| summary | `duration,partialDuration,trackCount,artistCount,repeatCount,otherCounts` with counts keyed by non-track type |
| tempo | `known,trackCount,min,median,mean,max` or `positions:[{position,bpm}]` with --by-position |
| artists | `trackCount,artists:[{id,name,count,percent}]` |
| releases | `decades:[{decade,count}]` using numeric decade start or null |
| compare | `leftId,rightId,shared,leftOnly,rightOnly,overlap` with three ID arrays and intersection/union ratio |
| reuse | `playlistIds,tracks:[{id,playlistIds,count}]` ranked by descending count then first encounter |
| coverage | `trackCount,known,entries:[{position,entryId,missing}]` with known counts keyed by field and arrays of missing field names |
| duplicates | `by,groups:[{value,entries:[{id,position,entryId}],extra}]` where value is the grouping ID or ISRC, extra is null for ISRC |
| availability | `entries:[{position,entryId,id,availability}]` |
| alternatives | `position,entryId,original,candidates,reason` with a track object and array of track objects, using null for unknown candidates and [] for none |

## Proposal rows

- List rows contain `id,state,deadline`. Reject returns the same shape. Preview adds `accountId,target,changes,skipped` and for playlists `before,after`. Target is the playlist ID, `new` or `collection`. A no-op returns the preview shape with null ID, state and deadline and empty changes. Skips are `{input,reason}` with one-based input index.
- Playlist snapshots are `{id,name,description,visibility,entryCount,trackCount,duration,partialDuration,entries}`. Use null for the absent side of creation or deletion. Entries are `{position,type,id,entryId,addition}`. New slots use null entryId and the addition change number. Existing slots use null addition. New playlist IDs are null until assigned.
- Application and retry return `id,state,deadline,verified,failed,pending,unverified` with four arrays of change numbers and `created:{id,link}` for verified creation. Show returns the preview plus this progress when approved. Include `differences:[{field,expected,observed}]` for mismatches, with typed values. Diagnostics give the stopping reason on stderr. See [examples and exits](CLI.md#handling-a-partial-write).
- Change number is array index plus one. Group adjacent compatible additions at one anchor or removals in batches of at most 50. Give a replacement insertion and removal separate requests. Each other operation is one request. Include a one-based `request` on **every** change whenever any request contains multiple changes. Otherwise the change number is the request number.

| Change op | Other fields |
| --- | --- |
| create, edit | `name,description,visibility` for creation or just changed settings for edit |
| delete | None beyond the reviewed target and before snapshot |
| add | `ref,beforeEntryId` typed media reference and original anchor ID or null for end |
| remove, move | `ref,entryId` plus `beforeEntryId` for move, null for end |
| save, unsave | `ref` typed collection reference. The reviewed transition is absent to present or present to absent respectively. |
