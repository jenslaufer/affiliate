# Security policy

This service handles money and personal data (partner emails, IBANs, tax data), and a live instance serves real programs. Please report vulnerabilities privately.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting: open the repository's **Security** tab and click **Report a vulnerability**. Do not open a public issue, pull request or discussion for a security problem.

Please include:

- the affected component (API route, webhook, snippet, SPA) and the version or commit,
- steps to reproduce, ideally as a request sequence or a failing test,
- the impact you expect, e.g. cross-program data access or forged commissions.

We confirm receipt within 5 working days and keep you informed until a fix ships. We credit reporters in the release notes unless they prefer otherwise.

## Scope

In scope: this repository's code and default configuration, including authentication, program (tenant) isolation, Stripe webhook handling, the ledger and payouts.

Out of scope: denial of service by volume, findings that need a compromised admin account or server, and third-party services (Stripe, the OIDC provider).

Please do not test against instances you do not operate. Run the service locally instead; see the Quickstart in the README.

## Supported versions

Only the latest commit on `main` receives security fixes.
