# Contributing

Thanks for helping. Forks and pull requests are welcome.

## Before you start

- For anything larger than a small fix, open an issue first and describe the problem you see.
- Security problems go through [SECURITY.md](SECURITY.md), not through issues.

## Workflow

1. Fork the repository and create a branch from `main`.
2. Spec first: change [`api/openapi.yaml`](api/openapi.yaml), then run `make gen`. Never edit the generated `backend/internal/api/*.gen.go` or the copied `backend/internal/api/openapi.yaml`.
3. Write a failing test, then the code.
4. Run `make check`. It regenerates, lints and tests, and it fails on stale generated code. `make e2e` runs the Playwright suite (needs `npx playwright install chromium`).
5. Open a pull request. Say what changed and why, and how you tested it.

## Rules the code relies on

- Tests never call Stripe or the OIDC provider. Use `stripex.Fake` and the test JWKS in `backend/internal/testutil`.
- Never log emails or IBANs. Log Stripe and partner IDs only.
- The ledger is append-only. Corrections are new entries.
- Money is int64 minor units. Rounding happens only in `money.Percent` and `money.Ratio`.
- Never call Stripe inside a write transaction.
- Every query that reads or writes program data filters by the program (tenant).

[CLAUDE.md](CLAUDE.md) holds the same rules as a brief for coding agents, and [README.md](README.md) holds the details.

## License

By contributing, you agree that your contributions are licensed under the [MIT License](LICENSE).
