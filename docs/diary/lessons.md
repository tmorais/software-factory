# Verification lessons

31 PR folders, 31 distinct issues, 0 unlinked folders. 29 of 155 command slots lack a recognized exit.

Advisory only. See [scope and limitations](README.md) and [task diaries](tasks.json).

## Targeted Go race checks (4 issues)

Exercise the changed concurrent packages under the race detector. For event delivery, run `go test -race -count=10 -run Events ./internal/api` alongside the regular suite.

Regression idea — Disconnect an SSE reader during concurrent event delivery. Check the handler exits, other readers still receive updates and the race detector stays quiet.

Evidence from [#40](../proofs/pr-53/PROOF.md#L17), [#42](../proofs/pr-57/PROOF.md#L18), [#43](../proofs/pr-55/PROOF.md#L19), [#66](../proofs/pr-80/PROOF.md#L14).

## Database skips revisited (3 issues)

A green unit run can omit database cases. Check skips and run make test-pg against disposable Postgres before claiming database coverage.

Regression idea — Run without a DSN, then with Postgres. Check each skipped database case runs and reject a second skip.

Evidence from [#44](../proofs/pr-146/PROOF.md#L15) ([store test](../proofs/pr-146/pg.log#L17)), [#96](../proofs/pr-145/PROOF.md#L15) ([store test](../proofs/pr-145/pg.log#L17)), [#104](../proofs/pr-115/PROOF.md#L14) ([store test](../proofs/pr-115/pg.log#L17)).

## Separate JSON counts (8 issues)

Collect Go counts with a separate `go test -count=1 -json ./...` run. Keep GOFLAGS unchanged so nested go list calls retain their output format.

Regression idea — Run the architecture test with JSON scoped to go test and check nested go list still emits the expected package names.

Evidence from [#42](../proofs/pr-57/PROOF.md#L10), [#44](../proofs/pr-146/PROOF.md#L15), [#60](../proofs/pr-74/PROOF.md#L17), [#65](../proofs/pr-83/PROOF.md#L14), [#87](../proofs/pr-88/PROOF.md#L13), [#89](../proofs/pr-90/PROOF.md#L18), [#95](../proofs/pr-120/PROOF.md#L15), [#96](../proofs/pr-145/PROOF.md#L15).

## Dedicated database port (10 issues)

Use `scripts/reviewer-pg.sh port <PR>` and check availability before starting review Postgres. Point make test-pg at the selected instance.

Regression idea — Occupy the selected port and assert startup fails clearly without stopping the existing listener. Retry on a free port.

Evidence from [#41](../proofs/pr-58/PROOF.md#L21), [#50](../proofs/pr-52/PROOF.md#L16), [#54](../proofs/pr-56/PROOF.md#L8), [#66](../proofs/pr-80/PROOF.md#L13), [#72](../proofs/pr-76/PROOF.md#L14), [#92](../proofs/pr-98/PROOF.md#L17), [#99](../proofs/pr-103/PROOF.md#L17), [#100](../proofs/pr-101/PROOF.md#L13), [#105](../proofs/pr-106/PROOF.md#L12), [#107](../proofs/pr-108/PROOF.md#L12).
