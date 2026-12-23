#!/usr/bin/env python3
"""Pinned security scanners for this repo (spec 255, ADR-0029, P06, P08).

Vulnerability scanners must report nothing. Static analyzers must report exactly the counts in
security/baseline.json. The repository and its CI logs are public, so only counts are printed;
--details (refused in CI) shows the reports.

    scripts/security_scan.py [--details | --self-test]
"""

from __future__ import annotations

import argparse
import json
import os
import re
# Runs the pinned scanners with argument lists only, never a shell.
import subprocess  # nosec B404
import sys
import tempfile
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BASELINE = ROOT / "scripts" / "security" / "baseline.json"
REQUIREMENTS = ROOT / "scripts" / "security" / "requirements.txt"
GOVULNCHECK = "golang.org/x/vuln/cmd/govulncheck@v1.11.0"
GOSEC = "github.com/securego/gosec/v2/cmd/gosec@v2.31.0"


class ScanError(Exception):
    """A scanner or its setup did not run correctly. Never a pass."""


class Runner:
    """Runs commands inside one temporary directory, keeping their output off the console."""

    def __init__(self, work: Path, details: bool = False):
        self.work, self.details = work, details
        self.env = {**os.environ, "GOBIN": str(work / "gobin"), "GOTOOLCHAIN": shipped_go()}

    def run(self, args: list, cwd: Path = ROOT, ok: tuple = (0,)) -> str:
        args = [str(a) for a in args]
        try:
            p = subprocess.run(args, cwd=cwd, env=self.env, capture_output=True, text=True)  # nosec B603
        except OSError as e:
            raise ScanError(f"cannot run {Path(args[0]).name}: {e.strerror}") from e
        if p.returncode not in ok:
            # stderr holds setup and load errors, not findings. It is still only shown on request.
            tail = "\n" + p.stderr[-2000:] if self.details else ""
            raise ScanError(f"{Path(args[0]).name} exited {p.returncode}{tail}")
        return p.stdout

    def install(self, package: str) -> Path:
        """Build a Go tool with the shipped toolchain and keep that toolchain first on PATH for its `go list`."""
        goroot = self.run(["go", "env", "GOROOT"]).strip()
        if not self.env["PATH"].startswith(goroot):
            self.env["PATH"] = f"{goroot}/bin{os.pathsep}{self.env['PATH']}"
        self.run(["go", "install", package])
        return self.work / "gobin" / package.split("@")[0].rsplit("/", 1)[1]

    def report(self, name: str, text: str) -> None:
        if self.details:
            print(f"----- {name} -----\n{text}")


def shipped_go() -> str:
    """The toolchain of the factoryd image: stdlib advisories are judged against what ships."""
    text = (ROOT / "deploy" / "docker" / "factoryd.Dockerfile").read_text()
    m = re.search(r"^FROM golang:(\d+\.\d+\.\d+)", text, re.M)
    if not m:
        raise ScanError("no golang:X.Y.Z base image in factoryd.Dockerfile")
    return "go" + m.group(1)


def load(text: str) -> dict:
    try:
        data = json.loads(text)
    except ValueError as e:
        raise ScanError("report is not JSON") from e
    if not isinstance(data, dict):
        raise ScanError("report is not a JSON object")
    return data


# --- parsers: report text -> Counter of findings by severity ("all" when the scanner has none) ---


def govulncheck_ids(text: str) -> set:
    """Advisory IDs whose vulnerable symbol the code calls (govulncheck's own definition of affected)."""
    decoder, pos, ids, modules = json.JSONDecoder(), 0, set(), 0
    text = text.strip()
    while pos < len(text):
        try:
            msg, pos = decoder.raw_decode(text, pos)
        except ValueError as e:
            raise ScanError("govulncheck report is not JSON") from e
        while pos < len(text) and text[pos].isspace():
            pos += 1
        modules += len(msg.get("SBOM", {}).get("modules", []))
        finding = msg.get("finding")
        if finding and finding["trace"][0].get("function"):
            ids.add(finding["osv"])
    if not modules:
        raise ScanError("govulncheck scanned no modules")
    return ids


def gosec_counts(text: str) -> Counter:
    data = load(text)
    if data.get("Golang errors"):
        raise ScanError("gosec could not load some packages")
    if not data.get("Stats", {}).get("files"):
        raise ScanError("gosec scanned no files")
    return Counter(issue["severity"] for issue in data.get("Issues") or [])


def bandit_counts(text: str) -> Counter:
    data = load(text)
    if data.get("errors"):
        raise ScanError("bandit could not parse some files")
    if not data.get("metrics", {}).get("_totals", {}).get("loc"):
        raise ScanError("bandit scanned no code")
    return Counter(issue["issue_severity"] for issue in data.get("results", []))


def pip_audit_counts(text: str) -> Counter:
    deps = load(text).get("dependencies")
    if not deps or any("skip_reason" in d for d in deps):
        raise ScanError("pip-audit did not audit every dependency")
    return Counter(all=sum(len(d["vulns"]) for d in deps))


def npm_counts(text: str) -> Counter:
    meta = load(text).get("metadata", {})
    if not meta.get("dependencies", {}).get("total") or "total" not in meta.get("vulnerabilities", {}):
        raise ScanError("npm audit did not audit any dependency")
    return Counter(all=meta["vulnerabilities"]["total"])


# --- scanners ---


def govulncheck(r: Runner, modules: list) -> Counter:
    tool = r.install(GOVULNCHECK)
    ids = set()
    for module in modules:
        # -format json exits 0 even with findings: the report decides, a non-zero exit is a failed run.
        out = r.run([tool, "-format", "json", "-test", "./..."], cwd=module)
        r.report(f"govulncheck {module.name}", out)
        ids |= govulncheck_ids(out)
    return Counter(all=len(ids))


def gosec(r: Runner, module: Path) -> Counter:
    tool = r.install(GOSEC)
    out = r.work / "gosec.json"
    out.unlink(missing_ok=True)
    r.run([tool, "-fmt=json", f"-out={out}", "./..."], cwd=module, ok=(0, 1))
    if not out.exists():
        raise ScanError("gosec wrote no report")
    r.report("gosec", out.read_text())
    return gosec_counts(out.read_text())


def venv(r: Runner, name: str, *pip_args: str) -> Path:
    path = r.work / name
    r.run([sys.executable, "-m", "venv", path])
    r.run([path / "bin" / "python", "-m", "pip", "install", "-q", *pip_args])
    return path / "bin"


def bandit(r: Runner, tools: Path, targets: list, cwd: Path = ROOT) -> Counter:
    out = r.run([tools / "bandit", "-q", "-f", "json", "-r", *targets], cwd=cwd, ok=(0, 1))
    r.report("bandit", out)
    return bandit_counts(out)


def pip_audit(r: Runner, tools: Path, requirements: Path) -> Counter:
    out = r.run([tools / "pip-audit", "-f", "json", "--no-deps", "--disable-pip", "-r", requirements], ok=(0, 1))
    r.report("pip-audit", out)
    return pip_audit_counts(out)


def resolved_agent_requirements(r: Runner) -> Path:
    """What `pip install agents[local,dev]` gets today, as CI and the images do."""
    target = venv(r, "target", "--upgrade", "pip")
    r.run([target / "python", "-m", "pip", "install", "-q", "./agents[local,dev]"])
    out = r.work / "resolved.txt"
    out.write_text(r.run([target / "python", "-m", "pip", "freeze", "--exclude", "factory-agents"]))
    return out


def npm_audit(r: Runner, project: Path) -> Counter:
    out = r.run(["npm", "audit", "--json"], cwd=project, ok=(0, 1))
    r.report("npm audit", out)
    return npm_counts(out)


def tools_venv(r: Runner) -> Path:
    """pip-audit and bandit, installed once per run from the hash lock."""
    built = r.work / "tools" / "bin"
    return built if built.exists() else venv(r, "tools", "--require-hashes", "-r", str(REQUIREMENTS))


def scans(r: Runner) -> dict:
    """Scanner name -> callable returning its counts. Each runs on its own, so one failure hides no other."""
    return {
        "govulncheck": lambda: govulncheck(r, [ROOT, ROOT / "test" / "e2e"]),
        "gosec": lambda: gosec(r, ROOT),
        "pip-audit": lambda: pip_audit(r, tools_venv(r), resolved_agent_requirements(r)),
        "bandit": lambda: bandit(r, tools_venv(r), ["agents/src", "scripts"]),
        "npm-audit": lambda: npm_audit(r, ROOT / "console"),
    }


# --- planted samples: written only to a temporary directory, so nothing unsafe is ever in the tree (S255-7) ---

GO_SAMPLE = """package main

import (
	"net/http"

	"golang.org/x/text/language"
)

func main() {
	_, _, _ = language.ParseAcceptLanguage("en")
	_ = http.ListenAndServe(":0", nil)
}
"""


def write_samples(root: Path) -> None:
    (root / "go").mkdir()
    (root / "go" / "go.mod").write_text("module sample\n\ngo 1.26.0\n\nrequire golang.org/x/text v0.3.5\n")
    (root / "go" / "main.go").write_text(GO_SAMPLE)
    (root / "py").mkdir()
    (root / "py" / "sample.py").write_text("import pickle\nimport sys\n\npickle.loads(sys.stdin.buffer.read())\n")
    (root / "requirements.txt").write_text("urllib3==1.26.5\n")
    (root / "npm").mkdir()
    (root / "npm" / "package.json").write_text('{"name":"sample","version":"1.0.0"}\n')


def self_test_scans(r: Runner, samples: Path) -> dict:
    def go_module() -> Path:
        r.run(["go", "mod", "tidy"], cwd=samples / "go")
        return samples / "go"

    def npm_project() -> Path:
        r.run(["npm", "install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund",
               "lodash@4.17.20"], cwd=samples / "npm")
        return samples / "npm"

    return {
        "govulncheck": lambda: govulncheck(r, [go_module()]),
        "gosec": lambda: gosec(r, go_module()),
        "pip-audit": lambda: pip_audit(r, tools_venv(r), samples / "requirements.txt"),
        "bandit": lambda: bandit(r, tools_venv(r), ["py"], cwd=samples),
        "npm-audit": lambda: npm_audit(r, npm_project()),
    }


# --- verdicts: only names, severities and counts are printed (S255-5) ---

SEVERITIES = ("all", "HIGH", "MEDIUM", "LOW")


def describe(counts: dict) -> str:
    shown = [f"{s}={counts[s]}" for s in SEVERITIES if counts.get(s)]
    return " ".join(shown) or "none"


def gate(found: dict, baseline: dict) -> int:
    """found: scanner -> callable. Scanners absent from the baseline are allowed nothing."""
    status = 0
    for name, scan in found.items():
        try:
            counts = +scan()
        except ScanError as e:
            print(f"ERROR {name}: {e}")
            status = 2
            continue
        allowed = +Counter(baseline.get(name, {}))
        ok = counts == allowed
        print(f"{'PASS' if ok else 'FAIL'}  {name}: found {describe(counts)}, expected {describe(allowed)}")
        status = status or (0 if ok else 1)
    if status == 1:
        print("More than expected is a new finding: fix it. Fewer: lower scripts/security/baseline.json.\n"
              "Reports: make security ARGS=--details (local only).")
    return status


def self_test(found: dict) -> int:
    status = 0
    for name, scan in found.items():
        try:
            total = sum(scan().values())
        except ScanError as e:
            print(f"ERROR {name}: {e}")
            status = 2
            continue
        print(f"{'PASS' if total else 'FAIL'}  {name}: planted sample gave {total} finding(s)")
        status = status or (0 if total else 1)
    return status


def main(argv: list | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--details", action="store_true", help="print the scanner reports (local only)")
    mode.add_argument("--self-test", action="store_true", help="require every scanner to fail on a planted sample")
    args = parser.parse_args(argv)
    if args.details and os.environ.get("CI"):
        print("refused: CI logs are public, run --details locally")
        return 2
    with tempfile.TemporaryDirectory(prefix="security-scan-") as tmp:
        work = Path(tmp)
        try:
            r = Runner(work, args.details)
        except ScanError as e:
            print(f"ERROR setup: {e}")
            return 2
        if args.self_test:
            samples = work / "samples"
            samples.mkdir()
            write_samples(samples)
            return self_test(self_test_scans(r, samples))
        return gate(scans(r), json.loads(BASELINE.read_text()))


if __name__ == "__main__":
    sys.exit(main())
