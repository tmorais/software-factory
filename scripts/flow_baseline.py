#!/usr/bin/env python3
"""Baseline of the subagent delivery flow (spec: docs/specs/72-subagent-baseline.md).

  flow_baseline.py --fetch [--since 38] --snapshot-out snap.json [--json-out F] [--md-out F]
  flow_baseline.py --from snap.json [--json-out F] [--md-out F]

Stdlib only. --fetch shells out to `gh`; --from never touches the network. The snapshot is normalized
at fetch time: no logins, no comment bodies, only roles ("owner", "agent") and comment kinds.
"""
from __future__ import annotations

import argparse
import json
import math
import re
import subprocess
import sys
from datetime import datetime, timezone
from typing import Any, Callable

SCHEMA = "flow-baseline/v1"
COST_REASON = "token cost is not recorded in GitHub data"
CHANGES = "**Review: changes requested**"
REVIEW_PREFIX = "**Review"
SCENARIO_RE = re.compile(r"(?m)^###\s+S\d+-\d+\b")
PR_FIELDS = "number,title,createdAt,mergedAt,comments,commits,files,closingIssuesReferences,mergeCommit"

Runner = Callable[[list[str]], str]


def _ts(s: str) -> datetime:
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


def _hours(a: str, b: str) -> float:
    return round((_ts(b) - _ts(a)).total_seconds() / 3600, 2)


def _kind(body: str) -> str:
    if body.startswith(CHANGES):
        return "changes_requested"
    if body.startswith(REVIEW_PREFIX):
        return "review"
    return "other"


# ---------------------------------------------------------------- fetch

def gh_runner(args: list[str]) -> str:
    return subprocess.run(["gh", *args], check=True, capture_output=True, text=True).stdout


_SECRET_RE = re.compile(
    r"(?i)[\w.+-]+@[\w-]+(?:\.[\w-]+)+|\bgh[pousr]_\w{20,}|\bgithub_pat_\w{20,}|\bsk-[\w-]{16,}|\bAKIA[0-9A-Z]{12,}")


def scrub(text: str) -> str:
    """Titles are the only free text kept; drop anything shaped like an email or a token."""
    return _SECRET_RE.sub("[redacted]", text)


def _role(login: str, owner: str) -> str:
    return "owner" if login.lower() == owner.lower() else "agent"


def build_snapshot(run: Runner, repo: str, since: int, fetched_at: str, epic: int | None = 49) -> dict[str, Any]:
    owner = repo.split("/")[0]
    listed = json.loads(run(["pr", "list", "-R", repo, "--state", "merged", "--limit", "500", "--json", "number"]))
    numbers = sorted(p["number"] for p in listed if p["number"] >= since)
    issues: dict[int, dict[str, Any]] = {}
    prs = []
    for n in numbers:
        pr = json.loads(run(["pr", "view", str(n), "-R", repo, "--json", PR_FIELDS]))
        linked = []
        for ref in pr.get("closingIssuesReferences") or []:
            i = ref["number"]
            if i not in issues:
                iv = json.loads(run(["issue", "view", str(i), "-R", repo, "--json", "createdAt,closedAt,state"]))
                issues[i] = {"number": i, "created_at": iv.get("createdAt"), "closed_at": iv.get("closedAt")}
            linked.append(issues[i])
        paths = [f["path"] for f in pr.get("files") or []]
        specs = [p for p in paths if re.fullmatch(r"docs/specs/\d+-.+\.md", p)]
        scenarios = None
        sha = (pr.get("mergeCommit") or {}).get("oid")
        if specs and sha:
            scenarios = 0
            for sp in specs:
                text = run(["api", "-H", "Accept: application/vnd.github.raw", f"repos/{repo}/contents/{sp}?ref={sha}"])
                scenarios += len(SCENARIO_RE.findall(text))
        prs.append({
            "number": n,
            "title": scrub(pr["title"]),
            "created_at": pr["createdAt"],
            "merged_at": pr["mergedAt"],
            "issues": sorted(linked, key=lambda x: x["number"]),
            "comments": sorted(
                ({"at": c["createdAt"], "role": _role(c["author"]["login"], owner), "kind": _kind(c["body"])}
                 for c in pr.get("comments") or []),
                key=lambda c: c["at"],
            ),
            "commit_times": sorted(c["committedDate"] for c in pr.get("commits") or []),
            "has_proof": f"docs/proofs/pr-{n}/PROOF.md" in paths,
            "spec_scenarios": scenarios,
        })
    snap: dict[str, Any] = {"schema": SCHEMA, "repo": repo, "fetched_at": fetched_at, "since": since,
                            "prs": prs, "epic": None}
    if epic is not None:
        ev = json.loads(run(["issue", "view", str(epic), "-R", repo, "--json", "subIssues,state"]))
        subs = (ev.get("subIssues") or {}).get("nodes") or []
        snap["epic"] = {"number": epic, "sub_issues": sorted(
            ({"number": s["number"], "state": s["state"]} for s in subs), key=lambda s: s["number"])}
    return snap


# ---------------------------------------------------------------- metrics

def pct(values: list[float], q: float) -> float | None:
    """Nearest-rank percentile."""
    if not values:
        return None
    v = sorted(values)
    return v[max(0, math.ceil(q * len(v)) - 1)]


def median(values: list[float]) -> float | None:
    if not values:
        return None
    v = sorted(values)
    m = len(v) // 2
    return v[m] if len(v) % 2 else round((v[m - 1] + v[m]) / 2, 2)


def pr_metrics(pr: dict[str, Any]) -> dict[str, Any]:
    nulls: dict[str, str] = {}
    flags: list[str] = []
    comments = pr.get("comments") or []
    rounds = sum(1 for c in comments if c["kind"] == "changes_requested")
    reviews = [c["at"] for c in comments if c["kind"] in ("changes_requested", "review")]
    after: int | None = None
    if reviews:
        first = min(reviews)
        after = sum(1 for t in pr.get("commit_times") or [] if t > first)
    else:
        nulls["commits_after_first_review"] = "no review comment on the PR"
    wall = None
    if pr.get("created_at") and pr.get("merged_at"):
        wall = _hours(pr["created_at"], pr["merged_at"])
    else:
        nulls["wall_clock_hours"] = "PR has no created or merged time"
    cycle = None
    done = [i for i in pr.get("issues") or [] if i.get("created_at") and i.get("closed_at")]
    if done:
        cycle = _hours(min(i["created_at"] for i in done), max(i["closed_at"] for i in done))
    else:
        nulls["issue_cycle_hours"] = "no linked issue, or the issue is not closed"
    scen = pr.get("spec_scenarios")
    if scen is None:
        nulls["spec_scenarios"] = "no spec file in the PR"
    elif scen == 0:
        scen = None
        nulls["spec_scenarios"] = "spec in the PR has no '### S<issue>-<n>' scenario headings (pre-template format)"
    if not pr.get("has_proof"):
        flags.append("no-proof")
    nulls["cost_usd"] = COST_REASON
    return {
        "number": pr["number"], "title": pr["title"],
        "wall_clock_hours": wall, "issue_cycle_hours": cycle,
        "review_rounds": rounds, "sent_back": rounds > 0,
        "commits_after_first_review": after,
        "has_proof": bool(pr.get("has_proof")), "spec_scenarios": scen,
        "cost_usd": None, "flags": flags, "nulls": dict(sorted(nulls.items())),
    }


def aggregate(rows: list[dict[str, Any]]) -> dict[str, Any]:
    def stat(key: str) -> dict[str, Any]:
        vals = [r[key] for r in rows if r[key] is not None]
        return {"n": len(vals), "median": median(vals), "p90": pct(vals, 0.9)}

    n = len(rows)
    sent = sum(1 for r in rows if r["sent_back"])
    proofs = sum(1 for r in rows if r["has_proof"])
    return {
        "prs": n,
        "wall_clock_hours": stat("wall_clock_hours"),
        "issue_cycle_hours": stat("issue_cycle_hours"),
        "review_rounds": stat("review_rounds"),
        "commits_after_first_review": stat("commits_after_first_review"),
        "spec_scenarios": stat("spec_scenarios"),
        "cost_usd": {"n": 0, "median": None, "p90": None, "reason": COST_REASON},
        "sent_back": sent,
        "send_back_rate": round(sent / n, 3) if n else None,
        "prs_without_proof": n - proofs,
        "proof_coverage": round(proofs / n, 3) if n else None,
    }


def build_report(snap: dict[str, Any]) -> dict[str, Any]:
    rows = sorted((pr_metrics(p) for p in snap["prs"]), key=lambda r: r["number"])
    epic = snap.get("epic")
    out: dict[str, Any] = {
        "schema": SCHEMA, "repo": snap["repo"], "fetched_at": snap["fetched_at"], "since": snap["since"],
        "definitions": {
            "wall_clock_hours": "PR created to merged. The issue's In Progress time is not exposed by gh, so PR creation is the start.",
            "issue_cycle_hours": "earliest linked issue created to latest linked issue closed",
            "review_rounds": "comments starting '**Review: changes requested**'",
            "commits_after_first_review": "commits committed after the first comment starting '**Review'",
            "p90": "nearest rank",
        },
        "aggregate": aggregate(rows), "prs": rows,
    }
    if epic:
        subs = epic["sub_issues"]
        out["epic"] = {"number": epic["number"], "sub_issues": len(subs),
                       "done": sum(1 for s in subs if s["state"] == "CLOSED")}
    return out


# ---------------------------------------------------------------- render

def render_json(obj: dict[str, Any]) -> str:
    return json.dumps(obj, indent=2, sort_keys=True, ensure_ascii=False) + "\n"


def _f(v: Any) -> str:
    return "null" if v is None else str(v)


def render_md(report: dict[str, Any]) -> str:
    a = report["aggregate"]
    L = [f"# Baseline of the subagent delivery flow ({report['repo']}, PR #{report['since']} onward)", "",
         f"Snapshot taken {report['fetched_at']}. Generated by `scripts/flow_baseline.py` (spec 72, exit row 9 of spec 49).",
         "", "## Summary", "", f"PRs measured: {a['prs']}.", "",
         "| Metric | n | Median | p90 |", "|---|---|---|---|"]
    for key, label in [("wall_clock_hours", "Wall-clock per PR (hours)"), ("issue_cycle_hours", "Issue open to done (hours)"),
                       ("review_rounds", "Review rounds per PR"),
                       ("commits_after_first_review", "Commits after first review"),
                       ("spec_scenarios", "Spec scenarios per PR")]:
        s = a[key]
        L.append(f"| {label} | {s['n']} | {_f(s['median'])} | {_f(s['p90'])} |")
    L.append("| Cost per PR (USD) | 0 | null | null |")
    L += ["", f"- Cost per merged PR: **null**, {a['cost_usd']['reason']}.",
          f"- Sent back by the reviewer: {a['sent_back']} of {a['prs']} (rate {_f(a['send_back_rate'])}).",
          f"- PRs without a proof: {a['prs_without_proof']} of {a['prs']} (coverage {_f(a['proof_coverage'])}). "
          "They stay in every figure and are flagged below."]
    if "epic" in report:
        e = report["epic"]
        L.append(f"- Epic #{e['number']}: {e['done']} of {e['sub_issues']} sub-issues done at snapshot time.")
    L += ["", "## Definitions", ""] + [f"- `{k}`: {v}" for k, v in report["definitions"].items()]
    L += ["", "## Per PR", "",
          "| PR | Title | Hours | Issue hours | Rounds | Sent back | Commits after review | Proof | Scenarios | Flags |",
          "|---|---|---|---|---|---|---|---|---|---|"]
    for r in report["prs"]:
        t = r["title"].replace("|", "/")
        L.append(f"| #{r['number']} | {t} | {_f(r['wall_clock_hours'])} | {_f(r['issue_cycle_hours'])} | "
                 f"{r['review_rounds']} | {'yes' if r['sent_back'] else 'no'} | {_f(r['commits_after_first_review'])} | "
                 f"{'yes' if r['has_proof'] else 'no'} | {_f(r['spec_scenarios'])} | {', '.join(r['flags']) or '-'} |")
    L += ["", "## Null metrics and why", ""]
    reasons: dict[str, dict[str, list[int]]] = {}
    for r in report["prs"]:
        for k, why in r["nulls"].items():
            reasons.setdefault(k, {}).setdefault(why, []).append(r["number"])
    total = len(report["prs"])
    for k in sorted(reasons):
        for why, nums in sorted(reasons[k].items()):
            who = f"all {total} PRs" if len(nums) == total else f"{len(nums)} PRs: " + ", ".join(f"#{n}" for n in nums)
            L.append(f"- `{k}`: {why} ({who})")
    L += ["", "## Caveats", "",
          "- The owner and the reviewer agent post from the same GitHub account, so roles cannot separate them; every comment is `owner`.",
          "- Early PRs (before ADR-0021, ADR-0022 and ADR-0024) have no review comments, specs or proofs; they are flagged, not dropped.",
          "- Some PRs are opened only when the work is done, so wall-clock is a lower bound of the real delivery time.",
          "- Wall-clock includes waiting for the owner, not only agent working time.", ""]
    return "\n".join(L)


def load_snapshot(path: str) -> dict[str, Any]:
    with open(path, encoding="utf-8") as fh:
        snap = json.load(fh)
    if snap.get("schema") != SCHEMA:
        raise ValueError(f"unsupported snapshot schema: {snap.get('schema')!r}")
    return snap


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    src = ap.add_mutually_exclusive_group(required=True)
    src.add_argument("--fetch", action="store_true", help="read GitHub through gh")
    src.add_argument("--from", dest="from_file", help="read a saved snapshot")
    ap.add_argument("--repo", default="tmorais/software-factory")
    ap.add_argument("--since", type=int, default=38, help="lowest PR number to include")
    ap.add_argument("--epic", type=int, default=49)
    ap.add_argument("--snapshot-out")
    ap.add_argument("--json-out")
    ap.add_argument("--md-out")
    args = ap.parse_args(argv)
    try:
        if args.fetch:
            now = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
            snap = build_snapshot(gh_runner, args.repo, args.since, now, args.epic)
        else:
            snap = load_snapshot(args.from_file)
    except (subprocess.CalledProcessError, ValueError, OSError) as e:
        print(f"flow_baseline: {e}", file=sys.stderr)
        return 1
    report = build_report(snap)
    outs = [(args.snapshot_out, render_json(snap)), (args.json_out, render_json(report)), (args.md_out, render_md(report))]
    for path, text in outs:
        if path:
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(text)
    if not any(p for p, _ in outs):
        sys.stdout.write(render_md(report))
    return 0


if __name__ == "__main__":
    sys.exit(main())
