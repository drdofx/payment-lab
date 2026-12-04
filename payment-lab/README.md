# Payment Lab

A Laravel Go application that simulates a wallet payment and recovers when the issuer commits a debit but the response is lost. Laravel registers the HTTP routes, runs database migrations, and processes jobs. The Go payment engine stores payment state in SQLite. The issuer is [Wallet Ledger](../wallet-ledger/README.md), included in this repository.

## Run the demo

Start a development Wallet Ledger instance by following the [issuer setup](../wallet-ledger/README.md). Run the demo commands from this directory. Then run these commands with Go 1.27.2 or later and Python 3.

```sh
go build -o payment-lab .
python3 scripts/demo.py http://127.0.0.1:8080 ./payment-lab
```

The script starts the Laravel HTTP server, creates and funds a demo wallet, and submits a payment through the API. It drops the first issuer response, then starts a second Laravel worker after backoff. It checks the replayed operation ID, exactly one Rp100,000 debit, and a remaining wallet balance of Rp50,000. It uses a temporary payment database.

## Run the app

Use the defaults below or copy [.env.example](.env.example) to `.env` to configure the local issuer and SQLite file. Run migrations before restarting an existing server and worker after an update.

```sh
go run . migrate
go run . serve --port 8081
```

In another terminal, with the same environment, start the Laravel queue worker.

```sh
go run . queue:work
```

Submit and inspect a payment. Use an existing issuer wallet and a fresh lowercase UUID per intended payment.

```sh
curl -fsS http://localhost:8081/api/payments \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $PAYMENT_ID" \
  -d "{\"wallet_id\":\"$WALLET_ID\",\"amount\":\"100000\"}"
curl -fsS "http://localhost:8081/api/payments/$PAYMENT_ID"
```

- `ISSUER_URL` defaults to `http://127.0.0.1:8080`. Each payment database is bound to one URL. Keep the same issuer backing database and idempotency records when recovering payments.
- `PAYMENT_DB` defaults to `payments.db`. Use the same file from the server and worker. The API binds to localhost by default and is for local development.
- Jobs get up to three attempts with a two-second delay after a failed attempt. If enqueue fails or the job exhausts its attempts, submit the same ID, wallet and amount again.

## Laravel Go layout

- [Bootstrap](bootstrap/app.go) wires the API, database, jobs, and application services.
- [API routes](routes/api.go) call the [payment handlers](handlers/payments/payments.go). Handlers and [jobs](jobs/) share the payment engine through [services](services/services.go).
- [Database migrations](database/migrations/) manage the queue and payment tables. Existing SQLite databases keep their data, including pending jobs.
- [Feature tests](tests/feature/) boot the same Laravel configuration as the app. The [payment engine](payment/) owns payment state transitions and issuer calls.

Run `go test ./...` for the API and engine tests. See the [flow and data movement diagrams](../docs/flows.md), [spec](../docs/spec.md), and [plan](../docs/plan.md) for the current milestone and next steps.
