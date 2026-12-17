# PR #77 · ADR-0025 and self-hosting spec

Issue #61 · 2026-12-17 UTC · Reviewed `23107a5eeb0928ee66926cd7e4784348e5e0f68d` against merge base `a178ff43ae2544edc5274988ab7967dff89b3b53`.

Go 1.27.5 · Python 3.9.6 (scripts), 3.14.8 (agents) · Docker 29.10.2

| Local command | Exit | Pass / fail / skip | Seconds |
|---|---:|---|---:|
| make lint | 0 | clean / 0 / 0 | 1 |
| make test | 0 | 369 Go including subtests, 109 Python / 0 / 0 | 19 |
| make test-e2e | 0 | 1 / 0 / 0 | 7 |
| make test-pg | 0 | 68 / 0 / 0 | 2 |

Independent detached checkout. Go counts verified with JSON, Python with JUnit. Postgres ran on 127.0.0.1 port 55077 and was removed. Logs retain the last 300 lines plus any FAIL, SKIP or panic lines and are sanitized.

## Spec trace

exempt: docs-only. [Spec 49](../../specs/49-self-hosting.md) records the decision. No cutover or executable change.

| Behavior | Verification | Result |
|---|---|---|
| ADR-0025 appears in the generated log | build_decision_log.py and git diff --exit-code | PASS |
| Decision scope matches owner response | Compared model and conditional A0–A2 waiver against [owner confirmation](https://github.com/tmorais/software-factory/pull/77#issuecomment-7806275827) | PASS |
| Existing workflow and merge protections still work | TestEndToEnd and TestLandFailureModes | PASS |

## Review gates

| Gate | Result | Evidence |
|---|---|---|
| 1 | PASS | main, closes only #61, P13, ADR-0025, self-hosting, exemption matches project. Prior proof originates in 9556006. |
| 2 | PASS | Six green checks including compose-demo on the reviewed head. |
| 3 | PASS | ADR, generated log, spec and prior reviewer evidence only. |
| 4 | PASS | No code or enforcement changed. Local waiver limited to this repo, A0–A2 and rows 8–9. |
| 5 | PASS | Experimental two-way decision with fitness and kill criteria. Widening requires Council. Regeneration clean. |
| 6 | PASS | All four local commands passed. |
| 7 | PASS | Issue and PR specify docs-only exemption. |
| 8 | PASS | No secrets or binaries. Substantive commits cite pillar or ADR. |

## CI on reviewed head
- [egress](https://github.com/tmorais/software-factory/actions/runs/50108150142/job/154497614605) · SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50108150142/job/154497614593) · SUCCESS
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50108150254/job/154497613907) · SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50108150142/job/154497614884) · SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50108150142/job/154497613924) · SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50108150142/job/154497614465) · SUCCESS
