"""The owner CLI for the feedback inbox (spec 278)."""

import importlib.util
import io
import pathlib

import pytest

_PATH = pathlib.Path(__file__).resolve().parents[2] / "scripts" / "intake.py"
_SPEC = importlib.util.spec_from_file_location("intake_cli", _PATH)
intake = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(intake)


def test_show_removes_terminal_control_characters():
    dirty = {"evidence": [{"text": "a\x1b[31mred\x07\u202etxt\nnext\tcol\rover"}]}
    assert intake.clean(dirty) == {"evidence": [{"text": "a[31mredtxt\nnext\tcolover"}]}


def test_free_text_comes_from_a_file(tmp_path):
    f = tmp_path / "fb.md"
    f.write_text("# Export fails\n\nIt fails with $(rm -rf /) `x`\n")
    method, path, body = intake.request_for("add", {"INTAKE_FILE": str(f), "INTAKE_GROUP": "export"})
    assert (method, path) == ("POST", "/v1/signals")
    assert body["title"] == "Export fails"
    assert body["text"] == "It fails with $(rm -rf /) `x`"
    assert body["group_key"] == "export"
    assert body["external_id"] == intake.signal({"INTAKE_FILE": str(f)})["external_id"]
    approve = intake.decision(
        {"INTAKE_ACTION": "approve", "INTAKE_REV": "2", "INTAKE_CLASS": "bugfix", "INTAKE_FILE": str(f),
         "INTAKE_TARGET": "tmorais/factory-sandbox"}
    )
    assert approve == {
        "action": "approve",
        "revision": 2,
        "title": "Export fails",
        "body": "It fails with $(rm -rf /) `x`",
        "work_class": "bugfix",
        "target_repo": "tmorais/factory-sandbox",
    }


@pytest.mark.parametrize("api", ["http://example.com", "https://127.0.0.1:8080", "http://x@127.0.0.1", "http://10.0.0.1"])
def test_token_only_goes_to_loopback(api):
    with pytest.raises(SystemExit):
        intake.api_base({"INTAKE_API": api})


def test_token_is_never_read_from_the_environment(monkeypatch):
    monkeypatch.setattr(intake.sys.stdin, "isatty", lambda: False, raising=False)
    with pytest.raises(SystemExit, match="hidden prompt"):
        intake.owner_token({"INTAKE_TOKEN": "x" * 64, "FACTORY_OWNER_TOKEN": "x" * 64})


def test_keychain_token_is_read_from_the_pipe(monkeypatch):
    monkeypatch.setattr(intake.sys, "stdin", io.StringIO("piped-token\n"))
    assert intake.owner_token({"INTAKE_KEYCHAIN": "item"}) == "piped-token"


def test_failed_keychain_read_sends_nothing(monkeypatch):
    monkeypatch.setattr(intake.sys, "stdin", io.StringIO(""))
    with pytest.raises(SystemExit, match="Keychain"):
        intake.owner_token({"INTAKE_KEYCHAIN": "item"})
