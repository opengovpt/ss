# Security Policy

## Reporting a Vulnerability

Please report security issues privately via GitHub Security Advisories on
`opengovpt/ss` or by emailing security@opengov.pt.

## Security Model

- The root Go library (`github.com/opengovpt/ss`) validates all NISS, period,
  date, pagination, document ID, and remuneration batch inputs locally, refuses
  non-HTTPS endpoints for non-loopback hosts, never follows HTTP redirects with
  authentication headers, bounds response sizes to 8 MiB, checks CI
  `codigoResultado` status codes, distinguishes ambiguous post-transmission
  outcomes (`ErrUnknownOutcome`) from definite pre-send/API rejections, and
  scrubs credentials from error messages.
- The local daemon (`ssd app`) holds Segurança Social Direta credentials
  strictly in memory (never written to disk, logs, or API error responses),
  splits reader and browser-only approver bearer tokens, binds browser
  confirmations to the submission's SHA-256 digest, and requires explicit human
  review and confirmation in the browser using the approver token before
  transmitting any mutating or certificate-issuing operation (remunerations,
  obligation confirmation, payment document issuance/cancellation, worker
  admission, or ASCD-O113 declaration issuance) to Segurança Social. Connecting
  to Segurança Social Direta in the browser yields the session's approver token
  for that tab; opening a new tab while a session is already active requires
  re-entering the active session's NISS and password (rate-limited with a
  500 ms penalty and 60 s lockout after 5 consecutive failures).
- `ssd app` writes a `0600` local discovery file (`app.json`) containing only
  the loopback MCP endpoint and the reader token; Segurança Social credentials
  and the approver token are never written to disk.
- Confirm, cancel, and clear endpoints are never exposed over MCP, and
  interactive `/docs` is disabled in `ssd app` mode.
- In `ssd serve` mode, prefer `--token-file`, `--approver-token-file`,
  `--password-file`, and `--bearer-token-file` (`0600` files) rather than
  environment variables on shared Unix hosts where `/proc/<pid>/environ` may
  expose initial process environment strings.
