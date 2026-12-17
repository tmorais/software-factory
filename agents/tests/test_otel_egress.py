"""Exercise the real opt-in shell section with deterministic Compose responses."""
import subprocess
from pathlib import Path

import pytest

SCRIPT = (Path(__file__).resolve().parents[2] / "scripts/egress-check.sh").read_text()
SECTION = SCRIPT[SCRIPT.index("OTEL_PROBE="):SCRIPT.index('say "console"')]
HARNESS = r"""
set -u
fail=0
say() { echo "$*"; }
bad() { fail=1; echo "$*"; }
ok() { echo "$*"; }
COMPOSE=mock_compose
mock_compose() { echo "$5"; }
docker() {
  if [ "$1" = inspect ]; then
    if [ "${!#}" = host-edge-otel ]; then
      for p in 4317 4318 8889 16686; do echo "$p/tcp 127.0.0.1:$p"; done
    fi
    return 0
  fi
  for ((i=0; i<count; i++)); do echo "PASS ${!#}: check $i"; done
  return "$status"
}
fd() {
  [[ "$1" == *"-Y off"* ]] || return 1
  echo "  HTTP/1.1 $http"
}
EGRESS_CHECK_OTEL=$1 count=$2 status=$3 http=$4
"""


# spec: S60-1
# spec: S60-5
# spec: S60-6
@pytest.mark.parametrize("enabled,count,status,http,expected", [
    (0, 0, 137, 500, 0),
    (1, 7, 0, 200, 0),
    (1, 7, 137, 200, 1),
    (1, 1, 0, 200, 1),
    (1, 7, 0, 302, 1),
])
def test_otel_probe_completion(enabled, count, status, http, expected):
    args = [str(x) for x in (enabled, count, status, http)]
    result = subprocess.run(
        ["bash", "-c", HARNESS + SECTION + '\nexit "$fail"', "test", *args],
        capture_output=True, text=True,
    )
    assert result.returncode == expected, result.stdout + result.stderr
    assert ("otel profile: skipped" in result.stdout) == (enabled == 0)
