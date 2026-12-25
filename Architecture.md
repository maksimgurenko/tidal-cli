# TIDAL CLI architecture

[Product requirements](README.md) · [130 scenarios](use-cases/README.md)

Build one Go executable for Linux. **Selection works on values. Approval works on an immutable plan.** Twelve fixture tracks illustrate G03. Varied pools must separately pass capacity checks. A later process can approve the exact list even if the recommendations have changed. A change to the destination invalidates the preview.

The executable currently has provisional help only. The packages, build and import check exist. The interfaces and behavior below are design decisions for implementation. `CLI.md` owns public syntax, help, interaction, output formats and exit behavior.

## Stack

| Decision | Practical reason |
| --- | --- |
| Go 1.26 minimum in [go.mod](go.mod), Go 1.27 toolchain for Linux builds | Named types separate track IDs from occurrence IDs. A single executable fits shell pipelines. [Internal packages](https://go.dev/doc/modules/layout) keep implementation details local. |
| [Cobra](https://github.com/spf13/cobra) | Handles nested parsing and contextual help. Keep its types in `cli` so tests can exercise the application without constructing commands. |
| [net/http](https://pkg.go.dev/net/http) and [encoding/json](https://pkg.go.dev/encoding/json) | Handwrite small request and response types for the supported subset of TIDAL v2. Retain linkage metadata, missing fields and unknown enum values. Generating the entire client would also expose internal operations. |
| [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) and [go-keyring](https://github.com/zalando/go-keyring) | Use the library's PKCE verifier, S256 challenge and exchange support. Keep renewable credentials in Linux Secret Service over the session D-Bus. This is a runtime dependency for persistent sign-in. |
| `database/sql` and [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) | A local transaction can claim a proposal once across processes and record recovery progress. Separate JSON files would require our own locking and crash recovery. The driver supports Linux amd64 without cgo. |
| Go modules, `testing`, `httptest`, `gofmt`, `go vet`, `go build` | Keep fixtures and tests beside each package. Build a Linux amd64 tarball with the single executable and publish a SHA-256 checksum per release. No daemon or server database. |

Python with Click and SQLite would make early experiments cheap, at the cost of managing a Python environment or bundling one. Rust with clap, reqwest and rusqlite would also support strong ID types and a native executable. Go gives us the needed type checks with a small synchronous HTTP and testing toolkit. Network waits and correctness of edits matter more here than CPU throughput.

Only Cobra and its dependencies are pinned today. Add the other libraries with their first consumers and commit `go.mod` and `go.sum` together. A separate Linux amd64 build with Go 1.27.5 and `CGO_ENABLED=0` compiled oauth2 v0.36.0, go-keyring v0.2.9 and modernc.org/sqlite v1.61.1 together and queried an in-memory SQLite database. This checked build compatibility only for that environment.

## Layout and ownership

Each row is a directory. Names in the last column describe the intended Go interface. I/O calls take a context for cancellation and return typed results and errors. Only the command wires concrete adapters.

| Directory | Owns | Interface and invariants |
| --- | --- | --- |
| [cmd/tidal](cmd/tidal/main.go) | Process lifetime | Construct dependencies, pass them to `cli.NewRoot`, run once and close resources. Keep adapters lazy so local work needs no login. |
| [internal/cli](internal/cli/root.go) | Terminal and pipes | Convert input to typed queries, intents or explicit decisions. Present results and route diagnostics. Never assemble HTTP operations. |
| [internal/music](internal/music/doc.go) | Shared values and pure analysis | `Track`, `Occurrence`, `Snapshot`, `AccountID`, `Summarize`, `Compare`, `FindDuplicates`. Preserve positions, unknown values and alternative recordings. |
| [internal/library](internal/library/doc.go) | Reads and source assembly | `Search`, `Resolve`, `Browse`, `Snapshot`, `BuildSelection`. Page through a read-only source, join metadata, combine seeds, load saved rules and report coverage. |
| [internal/selection](internal/selection/doc.go) | Rules and timed selections | `Build(candidates, rules) → Selection` with ordered sections, provenance, exclusion counts and gaps. Deterministic for fixed inputs and ordering. No I/O. |
| [internal/edit](internal/edit/doc.go) | Meaning of an edit | `Plan(intent, snapshots) → PlanResult` with concrete steps, skips and expected state after each step. Validate targets, membership, protected entries and duplicate policy. Pure. |
| [internal/review](internal/review/doc.go) | All playlist and collection writes | `Preview`, `List`, `Inspect`, `Reject`, `Approve`, `Retry`. Own the immutable proposal, decision state, preconditions, step authorization and verification report. |
| [internal/tidal](internal/tidal/doc.go) | TIDAL v2 wire details | `ReadPage` maps JSON:API to typed values. A separate `Send(authorizedStep)` executes one bounded mutation. No generic write method for callers. |
| [internal/session](internal/session/doc.go) | Identity, scopes and credentials | `SignIn`, `Current`, `Require`, `Logout` and an authenticated transport. Supply account identity and effective grants without exposing tokens to features. |
| [internal/store](internal/store/doc.go) | SQLite schema, migrations and transactions | `LoadRules`, `SaveRules`, `InsertProposal`, `Load`, `Claim`, `RecordStep`, `PurgeAccount`. Persist decisions made by review. No network calls. |
| [use-cases](use-cases/README.md) | Acceptance criteria | The scenario IDs remain the reference for tests and changes. |

### Allowed production imports

Arrows point from importer to imported package. Each row lists all permitted direct local imports. Runtime calls through injected interfaces can go in the other direction.

```text
cmd/tidal  ──► cli, library, review, session, store, tidal
cli        ──► library, review, session, music, selection, edit
tidal      ──► library, review, music, edit
store      ──► review, selection, music
session    ──► music
library    ──► selection, music
review     ──► edit, music
selection  ──► music
edit       ──► music
music          no local imports
```

The consumer declares the small interface it needs. For example, `review` needs a snapshot reader, account check, journal and single-step writer. The command injects `library`, `session`, `store` and the write side of `tidal` respectively. `library` gets only the read side. `session` supplies an HTTP transport to `tidal` and receives a purge callback from `store`. Go's implicit interface satisfaction avoids reverse imports. Keep wire types in `tidal`, SQL rows in `store` and the plan in `edit`. Add shared musical values to `music` only when their meaning is independent of those packages.

**Enforced now.** Go rejects import cycles and restricts access to `internal`. The root [architecture test](architecture_test.go) uses `go list` to check package presence, the arrows above and a small standard-library allowlist for `music`, `selection` and `edit`. It covers direct production imports in the active build configuration. Test imports, dynamic behavior and actual write authorization are outside this check. Review changes to the graph alongside the test.

**Enforce as features land.** Give `review.AuthorizedStep` private fields and no exported constructor. Reject its zero value. Expose the writer only to `review` at wiring time. Keep mutation routes private to `tidal` and exercise every public write path with a recording HTTP server. Import direction alone cannot prove that no other code sends a request.

### Where to implement a scenario

| IDs | Working path |
| --- | --- |
| A01–A08, B01–B06, C01–C13 | `library` uses `tidal` for search, inspection, suggestions, radio and mixes. Resolve typed links directly, keep batch results aligned with inputs and retain all seeds for shared recommendations. |
| D01–D08, F01–F02, F06–F07 | `library` distinguishes owned lists, saved references and typed favorites. Cross-playlist searches retain every occurrence and identify unreadable lists. |
| E01–E19, F03–F05 | `edit` plans creation, metadata, ordering, copies, deletion and membership changes. `review` governs every one. Removing a saved reference cannot delete its source. |
| G01–G18 | `library` loads sources and rules, `selection` builds sections and `store` persists reusable rules. |
| H01–H08, I01–I08 | `music` computes coverage, distributions, overlap and duplicate evidence. `library` finds alternatives. `edit` plans replacements respecting protected entries, relative order and size limits. Any change goes through `review`. |
| J01–J19 | `review` owns the decision and recovery workflow, `store` keeps it durable and `tidal` executes one step at a time. |
| K01–K16 | `session` handles access, `cli` handles streams, `review` supports cross-process decisions and `tidal` reports rate limits to the read workflow. |

## Data and access

### Reads and streams

Use the [Web API reference](https://tidal-music.github.io/tidal-api-reference/) and its [OpenAPI schema](https://tidal-music.github.io/tidal-api-reference/tidal-api-oas.json), checked at version `2026.12.22.1` on 2026-12-25. Recheck the operation, access tier, scopes and payload when implementing each endpoint. The prior client-credentials smoke check covered catalog search only. User login, personal grants, occurrence behavior and real metadata coverage remain unverified.

- **Identity.** Keep opaque string IDs as distinct Go types. A catalog key is resource type plus ID. A playlist occurrence belongs to a playlist and carries its own `itemId`, resource key and one-based position. ISRC suggests a recording match. It cannot authorize a substitution. Preserve videos, unavailable entries and unknown types in order. Stop an edit if a required entry cannot be addressed safely.
- **Pages.** `tidal` returns ordered linkage, hydrated details keyed by type and ID, and the next cursor. Request needed relationships explicitly. Join `included` resources back to linkage without sorting or deduplicating the linkage. For search, start at `searchResults` with `filter[query]` and page the chosen relationship. Follow its opaque `links.next` only on the trusted API origin. For a requested slice, preserve any unconsumed page offset with the continuation. Keep separate continuations per source.
- **Completeness.** `library` distinguishes a requested page with more available from a failed traversal. For a full snapshot, follow to exhaustion. A missing page, cursor loop, inconsistent snapshot or failed request yields partial data with source, reason and last safe continuation. Run requests sequentially with a 30-second timeout each. Stop on rate limits and report the minimum delay before a manual retry. Allow cancellation. No automatic retries. Partial data can inform inspection. It cannot satisfy a required exclusion list, write precondition or verification.
- **Missing values.** Preserve optional numeric and boolean presence, including real zero and false. Use exact decimal comparisons for BPM and normalized duration units for totals. Treat missing key, scale, tone tags or availability evidence as unknown. For regional subscription eligibility require a current matching-country `usageRules` record. A present subscription list containing `STREAM` qualifies, an explicit list without it excludes. Missing, conflicting or not-yet-effective evidence is unknown. Do not infer from deprecated availability or a successful metadata lookup.
- **Alternatives.** Keep original identifiers on all reads. Use client-credentials `GET /tracks` with `filter[isrc]` for B06 and I05 per [CLI](CLI.md#search-inspect-and-discover). The direct track replacement route is internal. Never use replacement substitution for snapshots.
- **Combined results.** `library` fully merges `similarTracks` in first-seen order with complete distinct seed credits before paging. Recompute the [combined cursor](CLI.md#search-inspect-and-discover) digest before returning a continuation slice. Refresh consumes the same unpaged result. No background fetching.
- **Evidence across pages.** For a required paged write snapshot (including deletion checks) perform two independent uncached traversals from page one. Require identical relevant metadata, membership, complete ordered resource and occurrence identities and any covered revision. Reject missing or duplicate entry IDs. Ignore approximate totals as proof. Stop on disagreement, never loop until two reads happen to match. At preview refuse the plan, before dispatch close on observed drift, during verification report uncertainty. Two matching observations cannot detect every intervening edit or prevent a later one. No documented playlist item revision guard was found.
- **Terminal handoff.** `cli` receives typed data, completeness and continuation separately from progress and sanitized errors. Both text and JSON use the same result. Keep data on stdout and diagnostics on stderr. Supply stable IDs, typed values and explicit missing values to the JSON renderer before field selection. Validate piped references and retain input order. A pipe supplies inputs only. An empty match set succeeds. Propagate invalid input, access denial, incomplete retrieval, conflicts and unverified writes distinctly so the interface can report actionable failures under K05–K12. Never include credentials or raw authorization responses. Use the [JSON contract](JSON.md) and one [safe text renderer](CLI.md#results-pages-and-fields) for data, errors, reinspection and prompts. Only prompt after successful rendering and flush.

### Account and local state

Follow TIDAL's [authorization guide](https://developer.tidal.com/documentation/api-sdk/api-sdk-authorization) and [app settings](https://developer.tidal.com/documentation/api-sdk/api-sdk-manage-apps). Implement [setup and credential routing](CLI.md#account-and-access) in `session`. Keep client ID, country and optional redirect in private local settings and read the secret without echo into Secret Service. Never ship a shared secret. Use app tokens for catalog work even when signed in. Send the effective country where supported. In particular, user-token search lists `search.read`, and the only listed user scope for batch and ISRC `GET /tracks` is internal. Neither route requires borrowing a user token.

1. Bind a short-lived listener only on the registered [loopback redirect](https://www.rfc-editor.org/rfc/rfc8252.html#section-7.3). Start the system browser with fresh state and an S256 challenge. Validate state and exchange the code using the original verifier and redirect. Discard temporary material on success, cancellation or timeout. Confirm TIDAL accepts the exact registration before enabling this flow.
2. Resolve the actual account ID and country via `users/me` and check effective grants on each operation. For repeat login request existing plus new access, verify the same identity and all requested grants before replacing stored credentials. A different account requires explicit logout. Check `user.read`, `playlists.read`, `playlists.write`, `collection.read` and `collection.write` individually as needed, plus `recommendations.read` for mixes. The schema marks broad `r_usr` and `w_usr` internal. A listed third-party scope does not establish the app's grant or permission on a specific target.
3. Keep access tokens in memory until expiry or process exit. Store refresh grants and any locally provisioned client secret separately in Secret Service, keyed by client and account where applicable. Reload the grant under the profile lock and persist rotations before reuse. Retain the old refresh grant if the response omits a replacement. Require sign-in on invalid grant. If the keyring is unavailable, fail credential-dependent work with a diagnostic. Never fall back to plaintext.
4. Use a private directory under `$XDG_STATE_HOME/tidal-cli` (default `$HOME/.local/state/tidal-cli`) with mode `0700`, local SQLite file `0600` and versioned migrations. Keep account-scoped saved rules until explicitly removed. No token or client secret belongs in a proposal, journal, log or rule.
5. Use one nonblocking advisory file lock per local profile for session and state work. Fail immediately on contention, including SQLite busy. Read stdin to EOF before locking. Resolve and store each preview under lock. Release before writing to a pipe or asking for approval, then reacquire and reload by ID for the decision. This allows a selection and its consumer to run in one pipeline. Hold through execution and recording, with no SQLite transaction open across HTTP. After output, reacquire before cleanup and require the same ID and report version. On contention or change leave the report intact. No generation counter, background sweeper or nested locks.
6. Require inspection of incomplete write reports before logout, even when personal access has expired. Disable the session and purge its proposals and journals together in SQLite, then delete the personal keyring grant. If deletion fails keep the session disabled and require cleanup via logout. Keep the app secret and saved rules. A subsequent login cannot recover old IDs.

## How a preview becomes a write

The [approval scenarios](use-cases/J-approval.feature) apply to a single favorite as well as a multi-request edit. `review` owns this protocol. `CLI.md` defines how to present its results.

### Freeze the reviewed operations (J01, J02, J06, J10)

Require a known account, an unambiguous target, sufficient rights and complete relevant snapshots. For read-only targets, explain the missing permission and offer a separately reviewed copy. `edit` resolves occurrence IDs, choices, shuffle order and skips once. Check duplicates against both the destination and earlier inputs. With A present and A, B, B incoming, skipping adds one B and records two different skip reasons. TIDAL's `onDuplicates` checks pre-request membership. Use `FAIL` on unexpected existing entries when skipping and `ADD` for reviewed repeats. Require confirmed eligibility for surviving playlist insertions. Recheck the frozen region and eligibility before sending. No effective changes means no approvable ID.

Freeze these together in one versioned payload, before any mutation.

- A fresh nonce, pending expiry, client and account IDs, region, required grants, targets, reviewed state, duplicate policy, skipped inputs with reasons and any supplied selection report. Include playlist `before` and `after` with metadata, visibility, ordered entries, counts and durations, marking unknowns and partial totals. Include exact membership changes for collections.
- An ordered `changes` list. Give every separately applicable change a stable **one-based index**, even within a batch. Number creation, a metadata PATCH, deletion, each addition, removal, move or membership change separately. Each replacement or refresh pair inserts one entry with `positionBefore` set to the outgoing item ID, verifies it, then removes that exact old ID. Stop on any omission. Rotation also adds before removing. Playlist positions are independent. Skips, verification reads and retries receive no change numbers.
- A fixed sequence of mutation requests with expected states before and after each request. Map each change to exactly one request and each batch entry to its change index in payload order, including repeats. Creation plus 52 additions means **53 changes in 3 requests**. Request 1 creates the playlist (change 1), request 2 adds entries 1–50 (changes 2–51) and request 3 adds entries 51–52 (changes 52–53). Bind the symbolic target only to the verified creation ID. Never regroup or renumber approved changes.

Simulate requests against the ordered entry list. Batch compatible additions or removals in order up to 50. Use one request per collection change. Each reviewed playlist insertion uses the original item ID as its anchor, omitting positionBefore for append. For moves, the schema permits up to 20 entries but does not guarantee the relative order of a moved block. Use **one** occurrence per PATCH. Walk the final sequence right to left. Skip fixed entries, and skip a movable entry already immediately before its desired successor (or already last). Otherwise move it before that successor by item ID, omitting meta at the end. For E08 move D before A, then C before D. Preserve unselected relative order and verify the simulation reaches the exact final sequence. Enforce the [edit ceilings](CLI.md#editing-playlists) on every intermediate size and the request count before persistence.

Use the full SHA-256 digest of the stored bytes as the proposal ID. Render both preview and reinspection from those bytes. Store decisions, returned IDs, attempts and evidence separately. The digest detects changes under a reviewed ID within the trusted local account.

### Decide, recheck and dispatch (J03–J05, K09)

1. Require approval of the full ID. Silence, EOF, inspection and piped input grant nothing. Rejection closes a pending ID. Under the profile lock validate the local client, account, payload version, digest, action, inspection requirements and deadline. Missing local sign-in blocks the decision. Never redo selection, recommendations or shuffle.
2. **Commit before checking.** Atomically consume a pending approval and record approval time and the one-hour deadline. In that same commit set a durable `checking` marker before any live precondition check. Use the same marker when leaving a verified checkpoint for the next request, including a recoverable retry. Read-only reconciliation never enters the send path. A marker left by interruption or failed outcome commit is closed to sends, including after restart. If this commit fails do no checks or sends.
3. Recheck actual identity, grant, target rights, metadata, membership, ordered occurrence identities and insertion eligibility against the frozen intermediate state. Confirmed change permanently closes as stale. Missing evidence stops the check. Preserve the previous journal and expected versus observed differences. A failure to commit stale leaves the marker, never a reusable approval.
4. Journal the resolved method, relative path, query, body, new idempotency key, change numbers and attempt time in one commit replacing `checking` with `in flight`. Only that process may dispatch once. Recheck cancellation and deadline immediately before sending. If demonstrably unsent, record as pending and close. If the record cannot be updated, treat as possibly sent. A surviving in-flight marker always means uncertain, even if the process actually died before sending.
5. Read back before advancing. Atomically persist observations, bindings and the verified checkpoint or final disposition. Only a completely verified request with work left can yield `recoverable`. Continue sequentially in this invocation or after interruption via explicit retry. Stop on cancellation, incomplete evidence, mismatch, expiry or local failure. Never lose the last durable marker. If local storage fails, report the last safe evidence and any uncertainty.

### Evidence, inspection and recovery (J07–J09)

Require the [public state and exit rules](CLI.md#proposal-states) across processes. Reconcile all changes by original number. Partition into verified by readback, conclusively failed, never attempted and unverified. Uncertainty takes precedence (8), then known incomplete work after any attempt (7). Only complete final verification permits success. Acknowledgement alone proves nothing. Check membership directly and deletion against a complete owned list with intact access.

**New identities.** Reserve a slot keyed by change number for each added occurrence. Persist a returned creation ID or add response evidence before readback when available. Compare complete pre/post sequences. Every retained entry must preserve its type, resource ID, occurrence ID and relative order. Match new distinct item IDs at the approved anchor in payload order, checking multiplicity and any returned IDs. A complete A,A insertion with new IDs x,y binds the first slot to x and the second to y. Persist bindings with the verified state before any later request. Compare these IDs on every later read, even after restart.

A missing response or optional add metadata requires the same unique evidence from readback. Credit an exact observed result without inferring who caused it. A skipped `NOT_FOUND` or `ALREADY_PRESENT` fails its change only when attributable and consistent with readback. For A,A with one unexplained or indistinguishable omission, mark both unverified. A definite refusal closes the ID, including a rate limit with proven non-application. A timeout, ambiguous 409, incomplete readback or mismatch cannot authorize a resend. Preserve independently established outcomes.

**Recovery.** On opening local state under lock, interpret abandoned markers before checking expiry. Follow [retention and inspection](CLI.md#proposal-states). Track successful delivery of the complete show report before clearing the inspection requirement or deleting evidence. If delivery or recording fails, retain the requirement. Never sweep unresolved attempts. New information from a read-only retry requires inspection again if work remains. A recoverable retry verifies the entire prefix before the first send of any unsent request. An uncertain retry is read-only forever for that ID, even if it resolves the attempt. A verified prefix followed by a definite refusal, partial batch, stale check or interrupted check needs a new preview for the remainder.

The [mutation contract](https://tidal-music.github.io/tidal-api-reference/tidal-api-oas.json) describes one-hour response replay but leaves refusal handling unclear. Never rely on replay, even for creation. Keep one key per request and disable automatic redirects and [transport retries for keyed writes](https://pkg.go.dev/net/http#Transport) with a dedicated HTTP/1.1 transport that disables connection reuse. No automatic retries on reads.

## Walkthrough 1 — Gym

[Selection G03, G13–G15](use-cases/G-selection.feature) · [Creation E01](use-cases/E-edit.feature) · [Approval J01–J03](use-cases/J-approval.feature)

1. `library` retrieves favorites, a public playlist and `similarTracks` in requested source order and page order. Preserve each candidate by source ordinal and occurrence within that source, with track ID, origin, seed and item ID where available. Fetching details once per ID must preserve all these slots. Report each source's coverage. The schema makes `bpm` optional and provides no catalog BPM filter.
2. `selection.Build` takes the same ordered occurrences from fixtures or `library`. Under default `skip`, keep the first occurrence of each exact track ID and merge all its origins. Under `keep`, retain every occurrence with its own provenance, including repeats within and across sources. Exclusions by track ID remove all matching occurrences. Each remaining occurrence can fill at most one slot.
3. Exclude unavailable and unknown streaming permission separately. Require known length only for timed work. Unknown BPM is allowed without a tempo constraint. For 130–145 BPM, include both bounds without rounding, doubling or halving. Count 138 as eligible, 150 as outside and missing BPM separately. Keep hard filters in force, including any artist cap across all sections and credits.
4. Assign whole tracks across sections jointly. Minimize the sum of absolute time differences, following `CLI.md` for deterministic ties, ordering within sections and artist spacing. Reconsider overlapping ranges before reporting gaps. With four distinct five-minute tracks at 100, 100, 115, 115 BPM, assign both 115s to the 100–115 warm-up and both 100s to the 90–105 cooldown. Both reach ten minutes. The full G03 fixture needs 2, 8 and 2 tracks respectively. G14 illustrates a different pool with only 36 qualifying workout minutes.

**Bound the search.** For untimed selections maximize count first. Follow [CLI tie rules](CLI.md#building-selections) for allocation and then spacing. Use deterministic depth-first branch and bound over eligible sections in request order followed by omission, with stable candidate ranks and exact duration units. Prune only proven losers, for example by optimistic remaining duration. For unconstrained untimed count take the ordered prefix directly. For spacing without a fixed sort, try permutations in rank order and stop at the first zero-conflict order. Count the root and every visited partial or complete assignment and spacing node, including pruned nodes, toward one shared million-state budget. Stop before exceeding it. No best-so-far result on exhaustion.

| Section | BPM | Target | G03 | G14 example |
| --- | --- | ---: | ---: | ---: |
| Warm-up | 100–115 | 10 min | 10 | 10 |
| Workout | 130–145 | 40 min | 40 | 36 |
| Cooldown | 90–105 | 10 min | 10 | 10 |
| Total | | 60 min | 60 | 56 |

**Carry the result across the pipe.** `selection` returns ordered occurrences and a report covering sources and coverage, origins, constraints, exclusions by reason, section targets, achieved durations, gaps or excess and remaining adjacent artist pairs. Counts for independent filters may overlap. G14's four-minute gap with complete sources is a valid result. Incomplete selection inputs cannot feed an edit.

`cli` preserves the top-level `report` through JSON row projection and passes it alongside the validated track rows to `review`. Only the supplied row IDs in array order identify inputs. Reject missing IDs. Never infer tracks from the report, follow a continuation or rerun rules. Apply the edit's own visible duplicate policy and show its skips separately. Freeze the supplied sequence, report and actual planned result together. Return the report unchanged at the top level in both JSON preview and reinspection, separate from destination changes. Saved rules are account-scoped instructions for a future selection.

**Create Gym.** With no edit skips, `edit` plans the 56-minute result, description `Intervals`, visibility `UNLISTED` (link accessible). After approval, `tidal` sends `POST /playlists`. Journal the returned ID, verify creation, then append reviewed batches of at most 50 via `POST /playlists/{id}/relationships/items`. Verify all pages, metadata and order including repeats. If creation loses its response, a playlist named Gym cannot establish identity. Without a durable returned ID, close to sends, leave additions pending and direct the user to inspect owned lists manually. Even an apparent match cannot resume the plan.

In the shorter `CLI.md` workout example, creating Gym and appending 105, 101, 106 uses two requests. Creation is change 1 and the three additions are changes 2, 3 and 4. Appending 101 and 102 to an existing playlist uses one request with changes 1 and 2, regardless of their final positions.

## Walkthrough 2 — Remove only the second A

[Browsing D04–D07](use-cases/D-browse.feature) · [Removal E07](use-cases/E-edit.feature) · [Approval J01–J10](use-cases/J-approval.feature) · [Separate invocation K09](use-cases/K-terminal.feature)

**Process one.** `library` resolves playlist P and follows `GET /playlists/P/relationships/items`. Suppose the page break falls between B and the second A.

| Position | Track | `meta.itemId` | Reviewed result |
| ---: | --- | --- | --- |
| 1 | A | a1 | Keep first |
| 2 | B | b1 | Keep second |
| 3 | A | a2 | Remove |
| 4 | C | c1 | Keep third |

`edit` resolves position 3 to `(P, tracks, A, a2)`. Missing or ambiguous occurrence identity stops planning. `review` persists the before and after sequences and returns the preview and its ID. The process exits without changing P.

**Process two.** Explicit approval of that ID loads the same payload. If another editor swapped the two A occurrences, even the visible sequence A, B, A, C would hide a conflict. Compare item IDs as well as resource IDs. If unchanged and authorized, send one `DELETE /playlists/P/relationships/items` with the journaled key and this body.

```json
{"data":[{"type":"tracks","id":"A","meta":{"itemId":"a2"}}]}
```

Repeat the complete paged comparison for readback. Only `A/a1, B/b1, C/c1` verifies the removal. `A/a2, B/b1, C/c1` is a discrepancy. Never select position 3 again on retry. If the reply was lost, reconcile the exact surviving identities without resending. The same comparison verifies a move by its resulting order.

**Partial failure is a separate case.** E07 has one change. For three individually dispatched favorites, suppose the first verifies, the second is refused and the third never starts. Record `verified [1]`, `failed [2]`, `pending [3]` and `unverified []` (exit 7). If change 2 timed out instead, move 2 to unverified until reconciliation (exit 8). If a read-only retry proves it took effect, credit 2 and require a fresh preview for 3. If the evidence is ambiguous, stop. If drift or expiry intervenes before sending 2, report 1 verified and 2–3 pending (exit 7). Even a later restoration cannot revive the approval.

## Building and testing

From the project root, run these offline with dependencies already cached.

```sh
gofmt -l cmd internal architecture_test.go
go mod tidy -diff
go mod verify
go vet ./...
go test -count=1 ./...
build_dir=$(mktemp -d)
CGO_ENABLED=0 go build -trimpath -o "$build_dir/tidal" ./cmd/tidal
"$build_dir/tidal" --help
```

Today these check the scaffold, import rules and provisional help. The Gherkin files have no executable steps. Add tests by scenario ID alongside each feature.

- **Unit tests.** Cover G03, G13 and G14 with overlapping ranges, unknown lengths in timed and untimed selections, repeated source occurrences under both policies, exact bounds, artist constraints and shortfalls. Test E07 with distinct item IDs. Check that the operation partitions cover every change exactly once across batches.
- **Light integration tests.** Use `httptest.Server`, real temporary SQLite files, fake time and a fake credential store. Round-trip a projected selection through preview and inspection. Run K09 across processes with contention, stale commit failure and restoration, crashes around each durable marker, lost responses, expiry during a send, logout before decision and failed output. Assert zero mutations before approval, no sends after stale detection or expiry and at most one dispatch per journaled request.
- **Smoke checks.** First check a local build and provisional help. As commands land, test pipes, stream separation and failure reporting against the public contract in `CLI.md`. Before enabling personal features, separately validate registration, refresh, actual grants, Secret Service and data coverage in an authorized environment. For live edit tests use disposable targets with explicit preview and approval for every change including cleanup.

A practical first slice is G03 with local fixtures. Then connect a paged read path, build E07 as a pure plan and test the J/K09 workflow across processes. Connect real mutations only after the approval and recovery tests pass.

## Validation gates

Development, debugging, CI and [T51](tickets/T51.md) use only isolated synthetic profiles, fake credentials and clocks, and Go httptest loopback servers. Reject unexpected requests and redirects. T45–50 rehearse the following gates offline. Only [T52](tickets/T52.md) may run live subchecks and sign off the candidate. Require T44 safety, proven live read prerequisites and Max’s explicit approval of each exact full proposal ID before each live change, including setup and cleanup. Mock success confers no live permissions.

These are proposed acceptance thresholds, with **no live pass claimed**. Record the app tier, region, fixture or source IDs, observed counts, first failure and elapsed times without credentials. Each owner keeps the dependent path disabled until its check passes.

| Stage and owner | Smallest useful evidence and decision |
| --- | --- |
| Offline · `selection` | Compare ordered optima and tie results against exhaustive enumeration on pools of up to eight tracks with overlaps, shared credits and varied lengths. Require exact agreement. Measure visited states and runtime for G03, G14 and varied pools of 100 and 1,000 with the three-section rules. Require G03 and G14 to finish exactly and larger runs to finish exactly or return the documented limit. A limit excludes that workload from capacity claims. Any false shortage or wrong optimum blocks the selector. |
| Clean profile · `session` and `tidal` | With authorization, start without settings or cached grants. Check missing setup and locked keyring failures without disclosure. Register and configure, search a known title signed out, retrieve known IDs and an ISRC, then repeat after login. Verify region and correct token route. Disable failed catalog operations individually. Require exact redirect registration, PKCE callback, valid identity, status, refresh across processes and same-account grant expansion before personal use. Test each read grant against known data, then require actual target rights for writes. |
| Read coverage · `library` | Check a known regional streamable and a restricted recording against current subscription rules, plus a known same-ISRC pair. Block eligibility-dependent features or alternative lookup respectively if unavailable. Verify complete ordered pages and seed attribution on known similarity results. Verify station, mix and page linkage separately before exposing each discovery source. |
| Workout · `library` and `selection` | Run the [three-section command](CLI.md#building-selections) against one authorized favorites library, one named public workout list and two recorded similar-track seeds. Record coverage per source, missing BPM, key, duration, streaming eligibility, qualifying minutes and achieved time per section. Require complete retrieval, proven allocation, clean tracks, artist cap two and 600/2400/600 seconds on that sample to claim the full workout. A gap or search limit blocks that claim. Keep honest coverage and shortfall reporting for supported inputs. |
| Write safety · `review` and `store` | First pass the offline approval, failure, restart and output tests above, including a page-one swap during pagination, repeated additions across batches and a 22-entry reversal. Require correct partitions, unchanged retained identities and zero unauthorized or repeated dispatches. Failure blocks all live mutation tests. |
| Authorized disposable targets · `review` and `tidal` | Only now test each operation with its real grants, **preview and explicit approval for each plan including cleanup**. Verify returned creation ID, anchor insertion before removal, A,B,A across pages, one-copy removal, a move and exact ordered IDs on reread. Test collection membership independently. On a paged target, change an already-read page via a separately approved edit between reads. Require detection and zero dispatch from the stale plan. A missing identity, undetected swap or mismatched outcome blocks that operation. Verify the workout's approved creation, link and full stored order before claiming the end-to-end journey. |
| Edit capacity · `review` | Under the same disposable-target approval rules, measure page size, total reads, rate limits and elapsed time for a 100-entry target with 25 single moves including every precheck and readback. Require exact final order within 30 minutes, leaving half the approval window. Check 101 entries or 26 requests fail before a preview ID. Until measured, keep untested sizes disabled outside approved validation. On failure lower the published ceilings to a demonstrated passing size and rerun boundary checks. |
