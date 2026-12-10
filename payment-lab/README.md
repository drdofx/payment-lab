# Payment Lab

A single-issuer payment gateway simulator built with Laravel Go. Merchants submit payments and query their status. The gateway asks the issuer to debit the wallet and retries with the same payment ID if the outcome is unknown. It also reconciles successful payments against a partner CSV. Laravel registers the HTTP routes, runs database migrations, and processes jobs. The Go payment engine stores payment state in PostgreSQL. The issuer is [Wallet Ledger](../wallet-ledger/README.md), included in this repository.

## Run the demo

Start Wallet Ledger and the PostgreSQL Compose service using the [manual testing guide](../docs/manual-testing.md#start-the-services). From this directory, with Go 1.27.2 or later and Python 3:

```sh
go build -o payment-lab .
python3 scripts/demo.py http://127.0.0.1:8080 ./payment-lab
```

The script starts the Laravel HTTP server, creates and funds a demo wallet, and submits a payment through the API. It drops the first issuer response, then starts a second Laravel worker after backoff. It checks the replayed operation ID, exactly one Rp100,000 debit, and a remaining wallet balance of Rp50,000. It creates a temporary database in the local Compose PostgreSQL service and drops that database after the run.

## Run the app

Copy [.env.example](.env.example) to `.env` on first setup. Start PostgreSQL and run migrations before the server and worker. The lab starts with a fresh PostgreSQL database; importing old SQLite data is outside this setup. The [manual testing guide](../docs/manual-testing.md) includes issuer startup and a reproducible test wallet.

```sh
docker compose up -d postgres
go run . migrate
go run . serve --port 8081
```

In another terminal, with the same environment, start the Laravel queue worker.

```sh
go run . queue:work
```

Submit and inspect a payment. Use an existing issuer wallet and a fresh lowercase UUID per intended payment.

```sh
curl -fsS http://127.0.0.1:8081/api/payments \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $PAYMENT_ID" \
  -d "{\"wallet_id\":\"$WALLET_ID\",\"amount\":\"100000\"}"
curl -fsS "http://127.0.0.1:8081/api/payments/$PAYMENT_ID"
```

- `ISSUER_URL` defaults to `http://127.0.0.1:8080`. Each payment database is bound to one URL. Keep the same issuer backing database and idempotency records when recovering payments.
- `DATABASE_URL` configures Laravel's PostgreSQL connection. Use the same URL from the server and worker. The example credentials and API bind address are for local development.
- Jobs get up to three attempts with a two-second delay after a failed attempt. The recovery sweep requeues stale pending payments with their original ID. Run `go run . schedule:work` for automatic recovery in local development, or `go run . payments:recover` for one sweep.

## Run the containerized stack

Use `docker compose -f compose.stack.yaml up -d --build` after starting Wallet Ledger. It builds one image for the API, worker, scheduler, and one-shot migration service. This stack uses a separate PostgreSQL volume from the host Go setup. [Compose setup and manual checks](../docs/manual-testing.md#run-payment-lab-entirely-in-compose)

## Reconcile payments

Run `go run . payments:reconcile /path/to/partner.csv IDR` to compare the partner snapshot against all successful payments in a single-currency lab database. The command prints a JSON report. The manual guide has an example based on a real issuer operation ID. [Manual reconciliation test](../docs/manual-testing.md#reconcile-a-partner-snapshot)

## Laravel Go layout

- [Bootstrap](bootstrap/app.go) wires the API, database, jobs, and application services.
- [API routes](routes/api.go) call the [payment handlers](handlers/payments/payments.go). Handlers and [jobs](jobs/) share the payment engine through [services](services/services.go).
- [Database migrations](database/migrations/) manage the queue and payment tables with Laravel’s migration runner and schema builder.
- The [payment model](models/payment.go) maps PostgreSQL rows. The engine uses Laravel’s query builders for conflict-safe inserts and guarded status updates. The form and engine share the ID and amount checks.
- [Feature tests](tests/feature/) boot the same Laravel configuration as the app. The [payment engine](payment/) owns payment state transitions and issuer calls.

With local PostgreSQL running and `.env` configured, run `go test ./...` for the API and engine tests. Laravel's test helper provisions an isolated test database. See the [flow and data movement diagrams](../docs/flows.md), [spec](../docs/spec.md), and [plan](../docs/plan.md) for the current milestone and next steps.
