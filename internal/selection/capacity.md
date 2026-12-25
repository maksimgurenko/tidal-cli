# Offline selector gate · T20

**Pass for the small fixtures.** Use the proven workout and shortfall cases for T43. Both larger sizes hit the allocation limit and remain outside capacity claims. Keep the shared budget unchanged. T47 needs its own measurements. No live service, account tier or region was involved.

Run from the repository root after any selector change.

```sh
go test -count=1 ./internal/selection -run TestExhaustiveSelection
go test -count=1 -v ./internal/selection -run Capacity
```

[The exhaustive reference](reference_test.go) matched all 864 pools (PCG(size, seed), sizes 0–8 and seeds 0–95). It checks every feasible assignment and every permitted permutation of the winning membership, including tie order, origins, adjacent credits, exclusions, gaps and excesses. Any disagreement blocks the selector. Each subtest name identifies the size and seed.

## Workloads

[The harness](capacity_test.go) uses fixture track IDs 1 through N. Timings below are one Linux amd64 run with Go 1.27.5, measuring Build only. Counts precede assignment and the global artist cap. Overlap counts toward both eligible sections. A limit consumes the full budget and returns an empty result.

| Input | Eligible | States | Time | Outcome |
| --- | --- | ---: | ---: | --- |
| G03, twelve five-minute tracks | 2 / 8 / 2 | 25 | 20.69 µs | 600 / 2400 / 600 s |
| G14, eleven four-minute tracks | 9 | 19 | 7.53 µs | 2160 s, gap 240 s, one missing and one outside BPM |
| Exact subset of varied pools, IDs 1–18 | 3 / 12 / 3 | 37 | 20.02 µs | 600 / 2400 / 600 s |
| 100, source order | 28 / 43 / 22 | 1,000,000 | 35.37 ms | SELECTION_LIMIT |
| 100, shuffled | 28 / 43 / 22 | 1,000,000 | 30.08 ms | SELECTION_LIMIT |
| 1,000, source order | 279 / 385 / 251 | 1,000,000 | 38.81 ms | SELECTION_LIMIT |
| 1,000, shuffled | 279 / 385 / 251 | 1,000,000 | 31.84 ms | SELECTION_LIMIT |

Three-section runs require clean tracks and cap every credited artist at two across 100–115, 130–145 and 90–105 BPM. Varied pools use PCG(20, N), 170–299 seconds, shared credits, explicit tracks and 103 BPM overlap. The first limit occurred on 100 candidates in source order during allocation. IDs 1–18 prove feasibility in both orders at both sizes. A reported shortage would fail the test.

For G18, eight five-minute solos in AAAABBBC order targeting 40 minutes required 17 assignment states. With spacing enabled, combined budgets of 18 and 106 exhausted during spacing (2.12 and 10.18 µs) with no usable result. At 107 states the proof completed in 6.23 µs.
