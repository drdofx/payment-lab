# Payment Lab

Payment Lab is a sandbox for wallet payments, double-entry accounting, payment reconciliation, and simulated merchant payouts. A single-issuer payment gateway built with Laravel Go accepts merchant payment requests, tracks their status, and retries issuer calls. The e-wallet issuer owns customer balances and posts debits and double-entry journals. A mock bank supports synchronous receipts and signed payout webhooks.

| Directory | Role |
| --- | --- |
| [wallet-ledger](wallet-ledger/README.md) | E-wallet issuer API and settlement CLI. Owns wallet balances, double-entry journals, and payout batches in MySQL. |
| [payment-lab](payment-lab/README.md) | Merchant-facing payment gateway API and worker. Stores payment status and queue jobs in PostgreSQL and runs CSV reconciliation. |

The two Go modules communicate over HTTP and use separate databases. The mock bank runs from the Wallet Ledger module and keeps its receipts in a local directory.

## Quickstart

From the repository root, with Docker Compose, Go 1.27.2 or later, and Python 3.10 or later:

```sh
python3 scripts/showcase.py
```

The demo starts disposable MySQL and PostgreSQL databases. It drops the issuer response after a debit commits, retries the payment with the original key, checks two successful payments against a partner CSV, and settles only the matched payment via a signed webhook. It uses its own Compose project and temporary data. The first run may take longer to download images and Go modules.

The terminal groups output by stage and prints the checks it verified.

```text
1. Isolated setup

2. Payment recovery
  pending → succeeded · one Rp100,000 debit

3. Reconciliation gate
  Held <operation id> · partner amount mismatch
  Admitted <operation id> · matched

4. Settlement webhook
  Batch <id> accepted · pending
  Bank restarted. Signed callback confirmed payout · settled

PASS · Payment-to-payout showcase
  Verified one debit per payment, one payout, and one settlement journal.
  Demo resources removed.
```

Run `python3 scripts/showcase.py --verbose` to see the Compose and service logs. The demo prints captured logs if a check fails. Set `NO_COLOR=1` for plain terminal output.

```mermaid
flowchart TB
    Merchant["Merchant"] --> Gateway["Payment gateway · Laravel Go"]
    Gateway --> State[("PostgreSQL payment state")]
    Gateway --> Issuer["E-wallet issuer · Wallet Ledger"]
    Gateway -->|"Reconciliation report"| Operator["Settlement CLI"]
    Operator --> Ledger[("MySQL ledger")]
    Issuer --> Ledger
    Operator --> Bank["Mock bank"]
    Bank -->|"Signed payout webhook"| Issuer
```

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
