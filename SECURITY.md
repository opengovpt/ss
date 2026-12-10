# Security Policy

## Reporting a Vulnerability

Please report security issues privately via GitHub Security Advisories on
`opengovpt/ss` or by emailing security@opengov.pt.

## Security Model

- The root Go library (`github.com/opengovpt/ss`) validates all NISS, period,
  and date inputs locally, refuses non-HTTPS endpoints for non-loopback hosts,
  never follows HTTP redirects with authentication headers, bounds response
  sizes to 8 MiB, and scrubs credentials from error messages.
- The local daemon (`ssd app`) holds Segurança Social Direta credentials
  strictly in memory (never written to disk, logs, or API error responses),
  splits reader and browser-only approver bearer tokens, and requires explicit
  human review plus password re-entry in the browser before submitting any
  mutating operation (remunerations, obligation confirmation, payment document
  issuance/cancellation, or worker admission) to Segurança Social.
- Confirm and cancel endpoints are never exposed over MCP.
