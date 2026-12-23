# CI performance (P11)

`scripts/ci_performance.py` measures the `ci` workflow against its objective: P99 of the last 10 qualifying pull
request runs is at most 360 s. Definitions and exit statuses are in
[spec 313](specs/313-ci-performance.md). It needs Python 3.12+ and a logged-in `gh`.

```sh
make ci-performance          # read-only; writes .ci-performance/dashboard.html
open .ci-performance/dashboard.html
```

After a change that fixes CI time, move `BASELINE` in the script so older runs stop counting.

## Hourly job (macOS, manual step)

Do not install it until #311 has merged and `BASELINE` holds its merge time (see the #313 comments).

The job runs every hour with `--act`. On a breach it opens one issue, or comments on the open one once a day, and
runs one unattended agent that comments a proposed fix there. The agent is Claude Code (`claude`, logged in) with
Read, Grep and Glob only, on a temporary copy of `origin/main`. Each run is capped at 15 minutes and 3 USD, with at
most 3 runs per issue. Nothing applies the proposal. To ask again, delete the proposal comment and
`.ci-performance/cache/agent-<issue>.attempts`.

Add a new issue to the project by hand (ADR-0021). Run these from the main checkout, not a worktree, after
`make setup`:

```sh
P=~/Library/LaunchAgents/com.software-factory.ci-performance.plist
sed -e "s#__REPO_DIR__#$PWD#g" -e "s#__HOME__#$HOME#g" \
  deploy/local/launchd/com.software-factory.ci-performance.plist > "$P"
launchctl bootstrap "gui/$(id -u)" "$P"
```

The log is `~/Library/Logs/com.software-factory.ci-performance.log`. To remove the job:
`launchctl bootout "gui/$(id -u)/com.software-factory.ci-performance" && rm "$P"`.
