# TIDAL CLI implementation tickets

Start with **[T01](T01.md)**. Twelve fixture tracks prove the core workout without infrastructure. **[T03](T03.md)** and **[T04](T04.md)** can start in parallel. Today [main](../cmd/tidal/main.go) and [Cobra](../internal/cli/root.go) provide placeholder help. [Import checks](../architecture_test.go) and package declarations exist. Feature behavior and executable scenario tests are future work. See the [command owners](T03.md#handler-handoffs).

## Delivery and coverage

Read top to bottom for one valid order. Start each ticket when its direct prerequisites land, except for the early read-only checkpoint in T46. Each [scenario](../use-cases/README.md) has one primary owner. The current files contain **130**, including C13, E17–19, G16–18, J11–19 and K13–16 beyond the original 110. A dash in the last column denotes supporting or integration work.

| Ticket | Requires | Primary scenarios |
| --- | --- | --- |
| [T01 · Build the offline 10/40/10 workout](T01.md) | — | G03 |
| [T02 · Preserve recording and occurrence identities](T02.md) | T01 | — |
| [T03 · Replace placeholder help and route commands](T03.md) | — | K12 |
| [T04 · Serialize profile access and migrate private state](T04.md) | — | — |
| [T05 · Render safe terminal and structured results](T05.md) | T03 | K05-K07 K10 K15 |
| [T06 · Configure the app and route catalog credentials](T06.md) | T04 T05 | — |
| [T07 · Traverse ordered JSON API pages safely](T07.md) | T02 T06 | K11 |
| [T08 · Search the catalog and complete queries](T08.md) | T07 | A01-A06 A08 B02 B03 K13 |
| [T09 · Sign in, renew grants and protect account identity](T09.md) | T02 T06 | K01-K03 K14 |
| [T10 · Inspect references and compare recordings](T10.md) | T08 T09 | A07 B01 B04-B06 |
| [T11 · Read playlists without losing occurrences](T11.md) | T07 T09 | D04-D06 D08 |
| [T12 · Resolve personal lists, membership and playlist hits](T12.md) | T11 | D01-D03 D07 F01-F02 F06-F07 |
| [T13 · Browse releases, similar music and radio](T13.md) | T10 | C01-C04 C06 |
| [T14 · List and open personal mixes](T14.md) | T07 T09 | C07-C09 |
| [T15 · Merge complete recommendations before paging](T15.md) | T12 T13 | C10-C13 |
| [T16 · Filter local occurrences and explain exclusions](T16.md) | T02 | G01 G04-G08 G13 |
| [T17 · Prove the best allocation and artist spacing](T17.md) | T16 | G02 G09-G10 G14 G16-G18 |
| [T18 · Build selections from complete ordered sources](T18.md) | T12 T13 T17 | C05 G11-G12 |
| [T19 · Save and rerun account-scoped selection rules](T19.md) | T18 | G15 |
| [T20 · Validate selector correctness and capacity offline](T20.md) | T17 | — |
| [T21 · Plan removal of one exact occurrence](T21.md) | T02 | — |
| [T22 · Require matching evidence across page boundaries](T22.md) | T12 | J12 |
| [T23 · Compile numbered changes into bounded requests](T23.md) | T21 | E18 |
| [T24 · Freeze and render the exact preview](T24.md) | T22 T23 | J01-J02 J10 |
| [T25 · Inspect retained reports and log out safely](T25.md) | T24 | K04 |
| [T26 · Claim once and permanently close stale approvals](T26.md) | T25 | J05 J11 J16 |
| [T27 · Journal and send one authorized request](T27.md) | T26 | — |
| [T28 · Verify effects and attribute each batch outcome](T28.md) | T27 | J07 J09 J13-J14 J19 |
| [T29 · Recover without resending attempted work](T29.md) | T28 | J08 J15 J18 |
| [T30 · Connect explicit decisions and cancellation](T30.md) | T29 | J03-J04 K09 K16 |
| [T31 · Remove selected entries across processes](T31.md) | T30 | E06-E07 |
| [T32 · Create playlists and insert eligible tracks](T32.md) | T10 T30 | E01 E04-E05 E19 J06 |
| [T33 · Carry ordered rows and reports through pipes](T33.md) | T18 T32 | K08 |
| [T34 · Change playlist details, clear or delete](T34.md) | T30 | E02-E03 E15-E16 |
| [T35 · Move, sort and freeze shuffles](T35.md) | T16 T30 | E08 E10-E11 E17 |
| [T36 · Replace one recording without losing the old copy](T36.md) | T31 T32 | E09 J17 |
| [T37 · Duplicate, merge and copy ordered tracks](T37.md) | T32 | E12-E14 |
| [T38 · Save and remove exact collection references](T38.md) | T10 T30 | F03-F05 |
| [T39 · Measure playlist content and overlap](T39.md) | T12 | H01-H08 |
| [T40 · Find duplicates and review alternatives](T40.md) | T10 T12 | I01-I02 I04-I05 |
| [T41 · Dedupe or rotate without disturbing protected entries](T41.md) | T33 T36 T40 | I03 I08 |
| [T42 · Refresh eligible slots from frozen recommendations](T42.md) | T15 T36 | I06-I07 |
| [T43 · Exercise the complete workout offline](T43.md) | T15 T19 T20 T33 | — |
| [T44 · Prove write safety and the second-copy journey](T44.md) | T14 T31 T34 T35 T37 T38 T41 T42 T43 | — |
| [T45 · Validate clean catalog access and recording evidence](T45.md) | T10 | — |
| [T46 · Validate personal authorization and discovery sources](T46.md) | T14 T15 T19 T25 T45 | — |
| [T47 · Measure real workout coverage](T47.md) | T43 T46 | — |
| [T48 · Validate approved edits on disposable targets](T48.md) | T44 T46 | — |
| [T49 · Measure the provisional edit ceilings](T49.md) | T48 | — |
| [T50 · Verify the saved live workout](T50.md) | T47 T48 | — |
| [T51 · Verify the integrated Linux release](T51.md) | T39 T49 T50 | — |

## Parallel work and handoffs

- After T02, selection T16–17 and pure edits T21 and T23 can proceed alongside reads. T18 joins sources and the solver. T24 joins complete snapshots and planning. After T30 start T31 and T34, plus T32 and T38 with T10 and T35 with T16. These edits can land independently. T33 joins selection and creation.
- T03 owns changes to `cmd/tidal/main.go` and `internal/cli/root.go`. Integrate registrations centrally from separate leaf files. T02 owns shared music types, T07 paging, T23 edit plan types and T24 proposal bytes. T25–30 evolve the same review protocol in order. Route migrations through T04's store owner and serialize `go.mod`/`go.sum` updates with T06. Coordinate transport changes through T27.
- Rehearse Gym in [T43](T43.md) and second-copy removal in [T31](T31.md), then repeat both at [T44](T44.md). Start T45 after T10. Run the [early T46 checkpoint](T46.md#early-checkpoint) as soon as T11 and T45 land. Finish T46 with the remaining prerequisites. T47 and T48 can then validate independently after their respective offline checks. T49 and T50 can use independent disposable targets.
- If a check names a later handler, use injected fixtures now and run that check in the named ticket once both sides land. It never holds the earlier ticket open. For example T31 runs the T26–27 removal smoke checks, each edit adapter exercises T28 as it lands and T32 runs T29’s addition recovery check.

## Applies to every ticket

Follow [package boundaries](../Architecture.md#allowed-production-imports), [J for all changes](../use-cases/J-approval.feature), [K for shell behavior](../use-cases/K-terminal.feature), [CLI](../CLI.md#command-reference) and [JSON](../JSON.md#result-rows). Add tests by scenario ID and examples/help for each leaf. Recheck public endpoint tier, grants and payload at implementation. Only review can authorize writes. Every remote change, including setup of test data and cleanup, needs explicit approval of its exact preview.

Run focused unit and light tests, gofmt, vet and import checks per change. Repeat relevant smoke checks after fixes. Full regression and coverage belong to T51 in the integrated checkout.

## Validation and release

- Use fixtures until the [authorized gates](../Architecture.md#validation-gates). T20 and T44–50 finish by recording **pass** or **blocked** per check, with evidence or the missing prerequisite. A blocked result completes scheduling only. Skip dependent live work and record why. Continue independent checks. Only current passing evidence permits use or a claim.
- Gate owners update the build defaults in [T03](T03.md) for the operations and sizes they prove. T45–46 cover access and individual read paths. T20 governs the selector. T47 and T50 govern workout claims. A proven gap can still be reported. A failed T44 blocks **all** live mutations including validation. T48 proves individual writes, T49 the supported ceilings. T51 checks the supported subset and keeps unproved paths disabled.
- Outside fixtures only the validation build may exercise an unproved operation or provisional size, solely for its authorized check with passed prerequisites. Use real credentials and normal safeguards there. Require exact preview and explicit approval for each mutation including setup, intervening edits, restoration and cleanup. Never relax deadlines, retry a send or bypass a failed safety check.

From the project root run the [backlog check](T51.md#backlog-check) without building Go or contacting TIDAL.

```sh
sed -n '/^```python$/,/^```$/p' tickets/T51.md | sed '1d;$d' | python3 -
```
