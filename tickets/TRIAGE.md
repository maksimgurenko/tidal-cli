# TIDAL CLI triage

This is the original implementation order. See the [ticket index](README.md) for current status.

## Start now

1. **[T01](T01.md) first.** Write `TestG03` beside `selection.Build`. Twelve five-minute tracks must fill 10/40/10 minutes in 2/8/2 slots. Test the overlapping ranges too. This proves the core idea offline and starts the shared `music` types for T02.
2. **[T03](T03.md) independently.** Own [main](../cmd/tidal/main.go) and [Cobra](../internal/cli/root.go). Give users matching `tidal help playlist add` and `tidal playlist add --help` without touching stdin, storage or auth.
3. **[T04](T04.md) independently.** Test immediate failure on lock contention and migration rollback in temporary SQLite files. Stay in `store`, expose a busy error for later CLI mapping and own `go.mod`/`go.sum` until T06.

Only these three are ready. T03 can parse inputs and inject fakes while T01 owns musical values and T04 owns storage. Keep [registrations central](README.md#parallel-work-and-handoffs). **First music result at T08** — a signed-out fixture search distinguishes two recordings of “Run”.

## Shortest useful demonstrations

- **Find a recording.** Take T01 → T02 and T03 → T05. Join T04 + T05 at T06, then T02 + T06 at T07 → T08. Check [`tidal search track Run --artist "Ida Vale"`](../CLI.md#first-search) for original 101 and live 102 in text and JSON.
- **Inspect it.** T09 can start alongside T07 after the same prerequisites. T08 + T09 → T10 shows recording details and unknown BPM. T07 + T09 → T11 shows track 101 twice on p7 with distinct entry IDs. **Schedule [T45](T45.md) immediately after T10.** As soon as T11 and T45 land with working setup, take the [early T46 checkpoint](T46.md#early-checkpoint) below.
- **Choose music.** After T02, T16 → T17 can run independently of reads. Join T12, T13 and T17 at T18. The [130–145 BPM p4 example](../CLI.md#build-a-workout) should return 105, 101, 106 in BPM order, 12 of 16 minutes, two outside range and one unknown. Keep the [report](../JSON.md#selection-report) on projection. At the million-state limit without proof, return `SELECTION_LIMIT`, no rows and no claimed gap. Run T20 after T17 before relying on results.
- **Approve one edit offline.** From T02 take T21 → T23. From T11 take T12 → T22. Join at T24, then T25 → T26 → T27 → T28 → T29 → T30 → T31 in order. [Preview removal of e73](../CLI.md#remove-only-the-second-copy), inspect it, then explicitly approve its full ID in another process. Expect zero writes before approval, one recorded DELETE and exactly e71/e72/e74 on reread. T40’s duplicate scan can wait.

## Recommended queue

**P0** search and inspection · **P1** workout and first fixture edit · **P2** broader features and gates · **P3** release. T39 analysis can wait until after both rehearsals. All tickets feed [T52](T52.md) through the offline candidate.

Follow the prerequisites. Skip blocked rows and continue independent work. **Wait** means dependencies only. **Clarify** also needs the routing decision below. **External** also needs authorization and real evidence.

| Ticket | Priority | Readiness | Requires | Next action and reason |
| --- | --- | --- | --- | --- |
| [T01](T01.md) | P0 | Ready | — | Fill exact sections without reusing a track. |
| [T03](T03.md) | P0 | Ready | — | Route help and syntax first. Disable unproved paths. |
| [T04](T04.md) | P0 | Ready | — | Test the private profile lock across processes. |
| [T02](T02.md) | P0 | Wait | T01 | Separate track, playlist and item IDs. Preserve unknowns. |
| [T05](T05.md) | P0 | Wait | T03 | Render safe text, typed JSON, diagnostics and exits. |
| [T06](T06.md) | P0 | Wait | T04 T05 | Exercise hidden setup and app credentials with fakes. |
| [T07](T07.md) | P0 | Wait | T02 T06 | Preserve ordered pages, repeats and regional evidence. |
| [T08](T08.md) | P0 | Wait | T07 | Test ranked search, ISRC, suggestions and continuation. |
| [T09](T09.md) | P0 | Wait | T02 T06 | Simulate PKCE, grant expansion and refresh with client ID. |
| [T10](T10.md) | P0 | Clarify | T08 T09 | Resolve mixed references and show same-ISRC alternatives. |
| [T45](T45.md) | P0 | Wait | T10 | Prove clean signed-out catalog routes and rights evidence. |
| [T11](T11.md) | P0 | Clarify | T07 T09 | Read paged entries by ID or link without collapsing copies. |
| [T12](T12.md) | P0 | Wait | T11 | Resolve owned/saved lists, ambiguity and membership. |
| [T13](T13.md) | P1 | Wait | T10 | Add ordered release, similar and radio readers. |
| [T16](T16.md) | P1 | Wait | T02 | Filter exact BPM locally. Count independent exclusions. |
| [T17](T17.md) | P1 | Wait | T16 | Prove joint allocation, caps and spacing within budget. |
| [T20](T20.md) | P1 | Wait | T17 | Compare exhaustive optima and measure 100/1,000-track pools. |
| [T18](T18.md) | P1 | Wait | T12 T13 T17 | Wire complete sources to `select`. Reject incomplete edit input. |
| [T21](T21.md) | P1 | Wait | T02 | Resolve original positions to exact occurrences once. |
| [T22](T22.md) | P1 | Wait | T12 | Require two matching complete uncached paged reads. |
| [T23](T23.md) | P1 | Wait | T21 | Simulate numbered batches, intermediate sizes and limits. |
| [T24](T24.md) | P1 | Wait | T22 T23 | Freeze exact preview bytes and skips without write access. |
| [T25](T25.md) | P1 | Wait | T24 | Require inspection of outstanding reports before logout or more work. |
| [T26](T26.md) | P1 | Wait | T25 | Claim once, recheck identity, rights and state. Permanently close stale IDs. |
| [T27](T27.md) | P1 | Wait | T26 | Journal each request before review sends it once. Forbid replay. |
| [T28](T28.md) | P1 | Wait | T27 | Read back identities and classify every change before advancing. |
| [T29](T29.md) | P1 | Wait | T28 | Resume only unsent work from verified checkpoints after inspection. |
| [T30](T30.md) | P1 | Wait | T29 | Test explicit decisions, failed flush, contention and cancellation. |
| [T31](T31.md) | P1 | Wait | T30 | Prove second-copy removal across processes on fixtures. |
| [T14](T14.md) | P2 | Wait | T07 T09 | Verify mix grants and ordered tracks for pipe tests. |
| [T15](T15.md) | P2 | Wait | T12 T13 | Merge all seed credits before paging recommendations. |
| [T19](T19.md) | P2 | Wait | T18 | Save account rules and recompute against changed sources. |
| [T46](T46.md) | P0/P2 | Wait | T14 T15 T19 T25 T45 | Finish grant, source, logout and rule-isolation checks after early P0 probe. |
| [T32](T32.md) | P2 | Wait | T10 T30 | Verify created ID before append. Recheck every insertion’s eligibility. |
| [T33](T33.md) | P2 | Wait | T18 T32 | Use ordered row IDs only. Preserve reports. Pipes never approve. |
| [T43](T43.md) | P2 | Wait | T15 T19 T20 T33 | Rehearse Gym, shortfall and lost creation response offline. |
| [T47](T47.md) | P2 | Wait | T43 T46 | Measure clean tracks, at most two per artist, on complete sources. |
| [T34](T34.md) | P2 | Wait | T30 | Distinguish metadata edits, clear and verified deletion. |
| [T35](T35.md) | P2 | Wait | T16 T30 | Freeze moves, stable sorts and shuffles. Test reversal. |
| [T36](T36.md) | P2 | Wait | T31 T32 | Verify replacement insertion before removing the original. |
| [T37](T37.md) | P2 | Wait | T32 | Test duplicate, merge and copy without changing sources. |
| [T38](T38.md) | P2 | Wait | T10 T30 | Verify exact collection membership and partial failure. |
| [T40](T40.md) | P2 | Wait | T10 T12 | Separate exact duplicates from possible ISRC matches. |
| [T41](T41.md) | P2 | Wait | T33 T36 T40 | Dedupe exact IDs and verify rotation before removals. |
| [T42](T42.md) | P2 | Wait | T15 T36 | Freeze refresh pairs and protect excluded positions. |
| [T44](T44.md) | P2 | Wait | T14 T31 T34 T35 T37 T38 T41 T42 T43 | Test every write route, crash, conflict and deadline offline. |
| [T48](T48.md) | P2 | Wait | T44 T46 | Validate each operation and the page swap on disposable targets. |
| [T49](T49.md) | P2 | Wait | T48 | Measure edit ceilings and retest any lower limits. |
| [T50](T50.md) | P2 | Wait | T47 T48 | Verify approved Gym creation, returned link, order and durations. |
| [T39](T39.md) | P3 | Wait | T12 | Test tempo and overlap reports before final regression. |
| [T51](T51.md) | P3 | Wait | T39 T49 T50 | Check supported subset, regression, coverage and Linux package. |
| [T52](T52.md) | P3 | External | T51 | Run isolated live subchecks and decide readiness. |

## Gate decisions

Through T51 these decisions apply to offline rehearsals only. Real authorization and evidence belong exclusively to the ordered subchecks of [T52](T52.md).

- **Read-only checkpoint, P0.** With authorization, a registered app, clean Linux profile and Secret Service, validate catalog routes separately at T45. Early T46 needs the exact callback, PKCE, identity/status, same-account grant expansion, refresh across two fresh Go processes and distinct, stable item IDs for repeats on an existing playlist. Create no target. Finish T46 only with all five listed prerequisites. [Python helper success](../dev/README.md) clears no Go ticket or gate.
- **First live edit.** [T44](T44.md) requires T01 through T43 except T39. It tests all write routes and pipe producers, including mixes, offline. Failure blocks **every** live mutation, including validation. [T48](T48.md#acceptance) also requires relevant T45/T46 passes and actual grants and rights at preview and dispatch. Repeat second-copy removal on an owned disposable target or separately prove creation first.
- **Every remote change**, including setup, intervening edits, restoration and cleanup, needs its own exact preview and explicit human approval. Require the full ID. Never pipe approval. Keep [review safeguards](../CLI.md#proposal-states) throughout, including 30 minutes to approve, one hour from approval, repeated preflight, journal before send, exact readback and read-only reconciliation for uncertain attempts. Never resend.
- **[Workout and size claims](../Architecture.md#validation-gates).** T47 can proceed independently of T48 with T20 correctness, T43 proof and relevant T45/T46 passes. Require complete favorites, one public list and two similar-track seeds. Only a proven 600/2400/600 seconds qualifies for T50, which also needs T44 safety and T48 creation, append and verification passes. T49 can run alongside T50 after T44 and T48 passes for moves, paging and setup. Prove 100 entries/25 moves within 30 minutes or lower the ceilings and retest. Claim the saved workout only within proven limits.
- **[Gate policy](README.md#validation-and-release).** Record pass or blocked per check for T20 and T44–T50. A block advances scheduling only. Skip dependent checks, continue independent ones and keep unproved paths disabled. Only an authorized validation build may probe unproved operations or sizes within provisional limits after prerequisite passes.

## Findings and verification

- **Stage [T03](T03.md#handler-handoffs) internally.** All 56 command paths, parsing, lifecycle and fixture/validation wiring precede T05. Review help and parsing first, then wiring. Keep all acceptance checks and the existing dependency.
- **Clarify routing before T10/T11 sign-off.** [Access rules](../CLI.md#account-and-access) distinguish public links from personal reads. [A07](../use-cases/A-search.feature) also expects equivalent typed IDs. Specify how a previously unseen playlist ID is classified. Add paired public link/ID and private ID fixtures, including missing grants and [no fallback on service errors](T10.md#acceptance).
- **Keep the graph.** T44 already reaches T31 via T41/T42 → T36. The direct edge highlights its second-copy test and costs no time. The [index](README.md#delivery-and-coverage) and queue each cover all 52 tickets once with the same 88 direct dependencies, acyclic and in order. All 130 scenarios across 11 features have exactly one primary owner. 36 tickets own scenarios and 16 support them. All 56 command paths map once.
- **Backlog check.** Validate links, coverage and dependencies with the [T51 checker](T51.md#backlog-check). It checks this report separately from ticket definitions.

```sh
sed -n '/^```python$/,/^```$/p' tickets/T51.md | sed '1d;$d' | python3 -
```
