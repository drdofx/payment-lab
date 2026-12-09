# Payment Lab

Payment Lab is a sandbox for wallet payments, double-entry accounting, payment reconciliation, and simulated merchant payouts. A single-issuer payment gateway built with Laravel Go accepts merchant payment requests, tracks their status, and retries issuer calls. The e-wallet issuer owns customer balances and posts debits and double-entry journals. A mock bank supports synchronous receipts and signed payout webhooks.

| Directory | Role |
| --- | --- |
| [wallet-ledger](wallet-ledger/README.md) | E-wallet issuer API and settlement CLI. Owns wallet balances, double-entry journals, and payout batches in MySQL. |
| [payment-lab](payment-lab/README.md) | Merchant-facing payment gateway API and worker. Stores payment status and queue jobs in PostgreSQL and runs CSV reconciliation. |

The two Go modules communicate over HTTP and use separate databases. The mock bank runs from the Wallet Ledger module and keeps its receipts in a local directory.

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

- [Manual testing](docs/manual-testing.md) walks through payments, recovery, reconciliation, double-entry, and both settlement modes. [Full Compose setup](docs/manual-testing.md#run-payment-lab-entirely-in-compose) runs the API, worker, and migrations in containers.

- [Background and flows](docs/flows.md) covers issuer responsibilities, data movement, retries, CSV reconciliation, and settlement callbacks.
- [Payment spec](docs/spec.md), [double-entry design](docs/double-entry.md), and [settlement spec](docs/settlement.md) describe the individual contracts.
- [Implementation plan](docs/plan.md) tracks completed work and remaining milestones.

Run tests from both modules. For Payment Lab, start PostgreSQL and copy `payment-lab/.env.example` to `payment-lab/.env` first:

```sh
(cd wallet-ledger && go test ./...)
(cd payment-lab && go test ./...)
```
