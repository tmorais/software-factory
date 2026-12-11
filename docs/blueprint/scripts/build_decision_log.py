#!/usr/bin/env python3
"""Regenerate decisions/decision-log.md from pillar decision tables and ADR headers.

Run from anywhere:  python3 docs/blueprint/scripts/build_decision_log.py
"""
import glob
import os
import re

os.chdir(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))

ROW = re.compile(r"\| (P\d\d-D\d\d) \| (.+?) \| (\w+) \| ([\w-]+) \| (\w+) \| (.+?) \|$")


def pillar_rows():
    rows = []
    for path in sorted(glob.glob("pillars/P*.md")):
        for line in open(path, encoding="utf-8"):
            m = ROW.match(line.strip())
            if m:
                rows.append((*m.groups(), path))
    return rows


def adr_rows():
    rows = []
    for path in sorted(glob.glob("decisions/ADR-*.md")):
        text = open(path, encoding="utf-8").read()
        title = text.splitlines()[0].strip("# ")
        field = lambda name: re.search(rf"\| {name} \| (.+?) \|", text).group(1)
        rows.append((title, field("Status"), field("Door").split(" ")[0], field("Revisit trigger"), path))
    return rows


def main():
    rows, adrs = pillar_rows(), adr_rows()
    one_way = sum(1 for r in rows if r[3] == "One-way")
    experimental = sum(1 for r in rows if r[2] == "Experimental")
    superseded = sum(1 for r in rows if r[2] == "Superseded")
    out = [
        "# Decision Log", "",
        "Single index of every decision in this repository. Generated from pillar tables and ADR headers;",
        "regenerate after any change (`python3 scripts/build_decision_log.py`). Do not edit by hand.", "",
        f"**Totals:** {len(rows)} pillar decisions · {len(adrs)} cross-cutting ADRs · "
        f"{one_way} one-way doors (Council approval) · {experimental} experimental bets · {superseded} superseded", "",
        "## Cross-cutting ADRs", "", "| ADR | Status | Door | Revisit trigger |", "|---|---|---|---|",
    ]
    out += [f"| [{t}](../{p}) | {s} | {d} | {r} |" for t, s, d, r, p in adrs]
    out += ["", "## Pillar decisions", "",
            "| ID | Decision | Status | Door | Confidence | Revisit when |", "|---|---|---|---|---|---|"]
    out += [f"| [{i}](../{p}) | {dec} | {s} | {d} | {c} | {r} |" for i, dec, s, d, c, r, p in rows]
    with open("decisions/decision-log.md", "w", encoding="utf-8") as fh:
        fh.write("\n".join(out) + "\n")
    print(f"{len(rows)} pillar decisions, {len(adrs)} ADRs")


if __name__ == "__main__":
    main()
