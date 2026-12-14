# Changelog

## Unreleased · 2026-12-14

- Preserve optional RFC 10023 directSale data in marketplace JSON without mixing DNS asking prices into fixed-price comparisons.

## 1.1.0 - 2026-12-14

- Report an HTTP 404 from the WHOIS API as unknown. It was reported as an unregistered domain, although the API answers unregistered names with HTTP 200, so a missing route would have marked every name as free.
- Accept CR-only line endings and a leading byte order mark in streamed marketplace replies.
- Limit RDAP, WHOIS API and IANA bootstrap responses to a fixed size, refuse redirects from the WHOIS API and add a timeout to the bootstrap download.

- Read streamed MCP marketplace replies, preserve unknown availability for name-only WHOIS results, and report failed text writes.

- Add bulk registration checks, marketplace price comparison by currency and read-only account monitoring commands.

- Add a rendered Cyclist.com historical-domain analysis report with timeline, development assessment, historical contacts, evidence links, and methodology caveats.
- Add a dependency-free local Wayback Machine domain-history sample that detects major historical changes, estimates the last developed capture, and extracts evidence-linked historical contact details.
- Decode raw archived gzip responses, exclude query-string variants from homepage sampling, and recognize historical frameset forwarding pages.
- Preserve historical frame destinations, reject short phone-number false positives, and retry failed raw captures through standard Wayback replay.
- Decode Cloudflare-protected email addresses embedded in archived contact pages.
- Distinguish sponsored domain directories and exposed server diagnostics from developed websites, and retain contact evidence from historical parked and forwarding phases.
- Reject bare numeric IDs, dates, IP addresses, and coordinate-like values from historical phone extraction.

## 2026-12-12

- Honor WHOIS availability and reject inconclusive responses.

## 2026-12-12

- Test WHOIS decoding against shared lookup fixtures.
