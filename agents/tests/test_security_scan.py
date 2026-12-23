"""Tests for scripts/security_scan.py (spec: docs/specs/255-security-scanners.md). No scanner or network runs."""

from __future__ import annotations

import importlib.util
import json
import sys
from collections import Counter
from pathlib import Path

import pytest

_SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "security_scan.py"
_spec = importlib.util.spec_from_file_location("security_scan", _SCRIPT)
assert _spec and _spec.loader
ss = importlib.util.module_from_spec(_spec)
sys.modules["security_scan"] = ss
_spec.loader.exec_module(ss)

BASELINE = {"gosec": {"HIGH": 1, "MEDIUM": 2}}
SECRET = "internal/secret.go:42 G999 GO-2099-0001"


def found(**counts):
    return lambda: Counter(counts)


def gosec_report(*severities, files=3, errors=None):
    return json.dumps({
        "Golang errors": errors or {},
        "Stats": {"files": files},
        "Issues": [{"severity": s, "file": SECRET} for s in severities],
    })


# spec: S255-1
def test_allowed_counts_pass(capsys):
    assert ss.gate({"gosec": found(HIGH=1, MEDIUM=2), "npm-audit": found(all=0)}, BASELINE) == 0
    assert capsys.readouterr().out.count("PASS") == 2


# spec: S255-2
@pytest.mark.parametrize("name,counts", [
    ("gosec", {"HIGH": 2, "MEDIUM": 2}),
    ("gosec", {"HIGH": 1, "MEDIUM": 2, "LOW": 1}),
    ("pip-audit", {"all": 1}),  # not in the baseline: allowed nothing
])
def test_a_new_finding_fails(capsys, name, counts):
    assert ss.gate({name: found(**counts)}, BASELINE) == 1
    assert f"FAIL  {name}" in capsys.readouterr().out


# spec: S255-3
def test_a_stale_baseline_fails():
    assert ss.gate({"gosec": found(MEDIUM=2)}, BASELINE) == 1


def test_the_committed_baseline_never_covers_a_vulnerability_scanner():
    assert set(json.loads(ss.BASELINE.read_text())) <= {"gosec", "bandit"}


# spec: S255-4
@pytest.mark.parametrize("parse,text", [
    (ss.gosec_counts, ""),
    (ss.gosec_counts, "[]"),
    (ss.gosec_counts, gosec_report(files=0)),
    (ss.gosec_counts, gosec_report(errors={"a.go": ["broken"]})),
    (ss.bandit_counts, json.dumps({"errors": [{"filename": "a.py"}], "results": []})),
    (ss.bandit_counts, json.dumps({"errors": [], "results": [], "metrics": {"_totals": {"loc": 0}}})),
    (ss.pip_audit_counts, json.dumps({"dependencies": []})),
    (ss.pip_audit_counts, json.dumps({"dependencies": [{"name": "a", "skip_reason": "no"}]})),
    (ss.npm_counts, json.dumps({"error": {"code": "ENOTFOUND"}})),
    (ss.govulncheck_ids, ""),
    (ss.govulncheck_ids, '{"config": {}}'),
    (ss.govulncheck_ids, '{"SBOM": {"modules": [{}]}} not json'),
])
def test_a_report_that_proves_no_scan_is_an_error(parse, text):
    with pytest.raises(ss.ScanError):
        parse(text)


# spec: S255-4
def test_a_crashed_scanner_is_an_error_and_hides_no_other(capsys, tmp_path, monkeypatch):
    monkeypatch.setattr(ss, "shipped_go", lambda: "go0.0.0")
    runner = ss.Runner(tmp_path)
    crash = lambda: runner.run([sys.executable, "-c", f"import sys; print({SECRET!r}); sys.exit(3)"])
    assert ss.gate({"gosec": crash, "npm-audit": found(all=1)}, {}) == 2
    out = capsys.readouterr().out
    assert "ERROR gosec" in out and "FAIL  npm-audit" in out and "PASS" not in out
    assert SECRET not in out


def test_parsers_count_findings():
    assert ss.gosec_counts(gosec_report("HIGH", "LOW", "LOW")) == Counter(HIGH=1, LOW=2)
    assert ss.pip_audit_counts(json.dumps({"dependencies": [{"name": "a", "vulns": [{}, {}]}]})) == Counter(all=2)
    reached = {"finding": {"osv": "A", "trace": [{"function": "f"}]}}
    imported_only = {"finding": {"osv": "B", "trace": [{"package": "p"}]}}
    stream = "\n".join(json.dumps(m, indent=2) for m in ({"SBOM": {"modules": [{}]}}, reached, reached, imported_only))
    assert ss.govulncheck_ids(stream) == {"A"}


# spec: S255-4
def test_a_setup_failure_exits_2(capsys, monkeypatch):
    def broken():
        raise ss.ScanError("no toolchain")

    monkeypatch.setattr(ss, "shipped_go", broken)
    assert ss.main([]) == 2
    assert "ERROR setup" in capsys.readouterr().out


# spec: S255-5
def test_output_carries_no_finding_details(capsys, tmp_path, monkeypatch):
    monkeypatch.setattr(ss, "shipped_go", lambda: "go0.0.0")
    runner = ss.Runner(tmp_path)

    def scan():
        report = gosec_report("HIGH", "HIGH")
        runner.report("gosec", report)
        return ss.gosec_counts(report)

    assert ss.gate({"gosec": scan}, BASELINE) == 1
    assert SECRET not in capsys.readouterr().out


# spec: S255-6
def test_details_are_refused_in_ci(capsys, monkeypatch):
    monkeypatch.setenv("CI", "true")
    monkeypatch.setattr(ss, "scans", lambda r: pytest.fail("must not scan"))
    assert ss.main(["--details"]) == 2
    assert "refused" in capsys.readouterr().out


# spec: S255-7
def test_self_test_needs_a_finding_from_every_scanner(capsys):
    assert ss.self_test({"gosec": found(HIGH=1)}) == 0
    assert ss.self_test({"gosec": found(HIGH=1), "bandit": found()}) == 1
    assert "FAIL  bandit" in capsys.readouterr().out


def test_go_code_is_scanned_with_the_shipped_toolchain():
    assert ss.shipped_go().startswith("go1.")
