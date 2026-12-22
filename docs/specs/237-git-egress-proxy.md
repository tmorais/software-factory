# Spec 237: git reaches GitHub through the egress proxy

| Field | Value |
|---|---|
| Issue | #237 |
| Pillar / ADR | P03 / ADR-0020 |
| Status | Implemented |

## Problem
In the local stack `factoryd` has no direct route out: GitHub is reached through `egress-factoryd` (ADR-0020).
`forge.Git` builds a clean environment for git and dropped the proxy settings, so every real fetch and push failed
with `Could not resolve host: github.com`.

## Scope
- **In:** git gets the process's proxy variables; git's output is withheld from errors unless the proxy URLs are plain.
- **Out:** proxy settings for other processes, custom CA variables, and errors from the Go HTTP client.

## Contract
`forge.Git` copies these variables, verbatim, into git's environment when they are set in the process (an empty value
counts as set): `HTTP_PROXY`, `http_proxy`, `HTTPS_PROXY`, `https_proxy`, `NO_PROXY`, `no_proxy`. Nothing else new is
copied. git and libcurl decide how to read them (for example, plain HTTP honours only lower case `http_proxy`).

A failed git command carries git's stderr (token redacted) only when every proxy variable other than
`NO_PROXY`/`no_proxy` is empty or is, in full, `scheme://host[:port][/]`: scheme `http`, `https`, `socks5` or
`socks5h`; host of letters, digits, dots and hyphens, or a bracketed IPv6 address; numeric port; no surrounding
whitespace or newline. For any other value (`@`, `%`, a path, no scheme, ...) the error is the exit status and
`git output withheld: the proxy URL is not a plain scheme://host:port`, without stderr or the value. git decodes
and re-encodes what it reads from a proxy URL before printing it, so credentials are not matched in its output.

Residual: a value with its `@host` left out (`http://user:1234`, `http://token`) has the form of a host and port, is
treated as one, and git can print it.

## Scenarios
### S237-1: git goes through the configured proxy
- **Given** `HTTPS_PROXY` points at a local proxy stub
- **When** git fetches an `https` remote with a token
- **Then** the stub receives `CONNECT <host>:443`, and that request carries no `Authorization` header
- **Test level:** unit

### S237-2: only the proxy variables are passed through
- **Given** none, or all six, of the proxy variables are set, plus other variables such as `ALL_PROXY`
- **When** git's environment is built
- **Then** it is the fixed clean environment, plus exactly the proxy variables that are set
- **Test level:** unit

### S237-3: proxy credentials stay out of errors
- **Given** a proxy URL that is not a plain `scheme://host:port`, including credentials git re-encodes, a `%40`
  separator and malformed URLs
- **When** a git command fails
- **Then** the error is the exit status and the fixed withheld message
- **And** with every proxy URL plain or empty, the error still carries git's stderr
- **Test level:** unit

## Non-functional
Hooks, user and system config, and terminal prompts stay disabled; the token stays per command and out of URLs and
config (P08). A missing or refusing proxy fails the command, as before.

## Open questions
None.
