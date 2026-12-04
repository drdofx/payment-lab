# Payment Lab

Payment Lab is a sandbox for exploring wallet payments, from submitting a payment and tracking its status to posting a debit in the issuer's ledger. It pairs a Laravel Go payment service with a Go and MySQL wallet issuer. CSV reconciliation is the next milestone.

| Directory | Role |
| --- | --- |
| [wallet-ledger](wallet-ledger/README.md) | Wallet issuer API. Owns wallet balances, debit operations, and the append-only ledger in MySQL. |
| [payment-lab](payment-lab/README.md) | Laravel Go orchestration API and worker. Stores payment status and queue jobs in SQLite. |

Each service has its own Go module. They communicate over HTTP and have separate databases.

## Run the demo

The end-to-end demo drops the issuer response after a debit commits. It verifies that a retry recovers the outcome and the issuer records exactly one debit.

From the repository root, with Docker Compose, Go 1.27.2 or later, and Python 3:

```sh
(cd wallet-ledger && docker compose up -d --build)
curl -fsS http://localhost:8080/health/ready
(cd payment-lab && go build -o payment-lab . && python3 scripts/demo.py http://127.0.0.1:8080 ./payment-lab)
```

Wait for issuer readiness before running the demo. The script creates a test wallet and starts the Laravel server and workers automatically.

## Continue development

- [Background and flows](payment-lab/docs/flows.md) covers issuer responsibilities, data movement, retries, and the proposed reconciliation flow.
- [Payment spec](payment-lab/docs/spec.md) describes the API contract and expected behavior.
- [Implementation plan](payment-lab/docs/plan.md) tracks the next milestone, CSV reconciliation against issuer operation IDs.

Run tests from both modules:

```sh
(cd wallet-ledger && go test ./...)
(cd payment-lab && go test ./...)
```
