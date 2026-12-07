# Payment Lab

Payment Lab is a sandbox for exploring wallet payments, from submitting a payment and tracking its status to posting a debit in the issuer's ledger. It pairs a Laravel Go payment service with a Go and MySQL wallet issuer. A Laravel console command compares successful payments with a partner CSV snapshot.

| Directory | Role |
| --- | --- |
| [wallet-ledger](wallet-ledger/README.md) | Wallet issuer API. Owns wallet balances, debit operations, and the append-only ledger in MySQL. |
| [payment-lab](payment-lab/README.md) | Laravel Go orchestration API and worker. Stores payment status and queue jobs in PostgreSQL. |

Each service has its own Go module. They communicate over HTTP and have separate databases.

## Run the demo

The end-to-end demo drops the issuer response after a debit commits. It verifies that a retry recovers the outcome and the issuer records exactly one debit.

From the repository root, with Docker Compose, Go 1.27.2 or later, and Python 3:

```sh
(cd wallet-ledger && docker compose up -d --build)
(cd payment-lab && docker compose up -d postgres)
curl -fsS http://localhost:8080/health/ready
(cd payment-lab && go build -o payment-lab . && python3 scripts/demo.py http://127.0.0.1:8080 ./payment-lab)
```

Wait for [issuer and PostgreSQL readiness](docs/manual-testing.md#start-the-services) before running the demo. The script creates a test wallet and starts the Laravel server and workers automatically.

## Continue development

- [Manual testing](docs/manual-testing.md) walks through payment success, duplicate requests, and declines. [Full Compose setup](docs/manual-testing.md#run-payment-lab-entirely-in-compose) runs the API, worker, and migrations in containers.

- [Background and flows](docs/flows.md) covers issuer responsibilities, data movement, retries, and CSV reconciliation.
- [Payment spec](docs/spec.md) describes the API contract and expected behavior.
- [Implementation plan](docs/plan.md) tracks completed work and remaining milestones.

Run tests from both modules. For Payment Lab, start PostgreSQL and copy `payment-lab/.env.example` to `payment-lab/.env` first:

```sh
(cd wallet-ledger && go test ./...)
(cd payment-lab && go test ./...)
```
