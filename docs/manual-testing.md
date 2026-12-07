# Manual payment testing

Use Docker Compose, Go 1.27.2 or later, Python 3, curl, and jq. Run the services against local development databases.

## Start the services

From the repository root:

```sh
(cd wallet-ledger && docker compose up -d --build)
(cd payment-lab && docker compose up -d postgres)
```

Wait until the issuer and PostgreSQL are ready:

```sh
curl -fsS http://127.0.0.1:8080/health/ready
(cd payment-lab && docker compose exec -T postgres pg_isready -h 127.0.0.1 -U payment_lab -d payment_lab)
```

From `payment-lab/`, copy `.env.example` to `.env` on first setup and migrate PostgreSQL:

```sh
cp .env.example .env
go run . migrate
go run . serve --port 8081
```

If you already copied an older template, add `APP_ENV=local` to your existing `.env` before running migrations. Laravel prompts for confirmation when the environment defaults to production.

Open a second terminal in `payment-lab/` and run `go run . queue:work`. For automatic recovery, run `go run . schedule:work` in a separate terminal. These processes read the same `DATABASE_URL` and `ISSUER_URL`. Run `go run . payments:recover` for one manual sweep of eligible pending payments.

## Create and fund a test wallet

In a third terminal:

```sh
issuer=http://127.0.0.1:8080/api/v1
lab=http://localhost:8081/api
new_id() { python3 -c 'import uuid; print(uuid.uuid4())'; }

wallet_id=$(
  curl -fsS "$issuer/wallets" \
    -H 'Content-Type: application/json' \
    -H "Idempotency-Key: $(new_id)" \
    -d "{\"owner_id\":\"manual-$(new_id)\",\"currency\":\"IDR\"}" |
  jq -er '.data.wallet_id'
)

curl -fsS "$issuer/wallets/$wallet_id/topup" \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $(new_id)" \
  -d '{"amount":"150000"}' | jq '.data.balance'
```

Expected balance is `150000.00`.

## Submit a payment and verify the debit

```sh
submit_payment() {
  curl -sS -w '\nHTTP %{http_code}\n' "$lab/payments" \
    -H 'Content-Type: application/json' \
    -H "Idempotency-Key: $1" \
    -d "{\"wallet_id\":\"$wallet_id\",\"amount\":\"$2\"}"
}

payment_id=$(new_id)
submit_payment "$payment_id" 100000
curl -fsS "$lab/payments/$payment_id" | jq
```

Expect HTTP `202` and `pending` on submission. Repeat the GET after the worker runs and confirm `succeeded` with an `operation_id`. Check the issuer:

```sh
curl -fsS "$issuer/wallets/$wallet_id" | jq '.data.balance'
curl -fsS "$issuer/wallets/$wallet_id/ledger" |
  jq '[.data.entries[] | select(.type == "PAYMENT") | {amount, operation_id}]'
```

Expect balance `50000.00` and one `PAYMENT` entry for `-100000.00` with the same operation ID.

## Check retries and declines

Run these after the first payment succeeds:

```sh
submit_payment "$payment_id" 100000
submit_payment "$payment_id" 1
declined_id=$(new_id)
submit_payment "$declined_id" 60000
curl -fsS "$lab/payments/$declined_id" | jq
```

| Case | Expected result |
| --- | --- |
| Same ID and amount | HTTP `200`, existing `succeeded` result and same operation ID |
| Same ID with changed amount | HTTP `409` |
| New payment above available balance | HTTP `202`, then `declined` with `INSUFFICIENT_BALANCE` on GET once the worker processes it |

Check the issuer balance and ledger again. They should still show Rp50,000 and exactly one payment debit.

To check recovery when the response is **lost after the debit commits**, follow the [fault-injection demo](../payment-lab/README.md#run-the-demo). It uses its own temporary PostgreSQL database and a new wallet, so it can run alongside the manual test.

## Reconcile a partner snapshot

On a fresh lab database after the successful payment above, read the issuer operation ID from the ledger, then create a partner CSV:

```sh
operation_id=$(
  curl -fsS "$issuer/wallets/$wallet_id/ledger" |
  jq -er '.data.entries[] | select(.type == "PAYMENT") | .operation_id'
)
printf 'operation_id,amount,currency\n%s,100000.00,IDR\n' "$operation_id" > /tmp/payment-lab-partner.csv
```

From `payment-lab/`, run:

```sh
go run . payments:reconcile /tmp/payment-lab-partner.csv IDR
```

Expect one `matched` result with that operation ID. If this lab database contains other successful payments, include them in the CSV to represent a complete snapshot. The command compares all successful payments in the database in one configured local currency.

| Report status | Meaning |
| --- | --- |
| `matched` | Operation ID, normalized amount, and currency agree |
| `mismatch` | Operation ID agrees, but amount or currency differs |
| `missing_lab` | Partner operation has no corresponding successful payment |
| `missing_partner` | Successful payment has no corresponding partner operation |

Try changing the amount or currency on the CSV row, adding a row with a new operation ID, or leaving only the header. Run the command again to see the discrepancy categories. Running it twice with unchanged inputs produces the same JSON. The command only reads inputs and outputs a report. Invalid rows or duplicate operation IDs produce an error before a report is emitted.

## Run Payment Lab entirely in Compose

Start Wallet Ledger first and wait for its readiness endpoint as shown above. Then, from `payment-lab/`:

```sh
docker compose -f compose.stack.yaml up -d --build
docker compose -f compose.stack.yaml ps -a
curl -fsS http://127.0.0.1:8081/up
```

The stack uses one Payment Lab image. Compose waits for PostgreSQL, runs `migrate --force` once, then starts the API, worker, and scheduler after migrations succeed. Expect the migration container to exit with status 0. The worker reaches Wallet Ledger as `http://api:8080` on the existing Wallet Ledger Compose network.

This stack has its own PostgreSQL volume and keeps PostgreSQL on the Compose network. A first run starts with an empty payment database. If the host Go API is already using port 8081, set `PAYMENT_STACK_HTTP_PORT=8082` before bringing the stack up and use that port for the checks.

Follow the same wallet and payment steps above with `lab=http://127.0.0.1:8081/api` or your chosen port. The worker runs in Compose, and issuer calls from your terminal still use port 8080. After creating the partner CSV, run the reconciliation command inside the Payment Lab image:

```sh
docker compose -f compose.stack.yaml run --rm --no-deps -T \
  payment-api payments:reconcile /dev/stdin IDR < /tmp/payment-lab-partner.csv
```

This is a single-host lab setup. The API binds to loopback on the host. For different database credentials, set both `PAYMENT_STACK_DB_PASSWORD` and `PAYMENT_STACK_DATABASE_URL` before initialization.

Stop the Payment Lab stack and keep its database volume with:

```sh
docker compose -f compose.stack.yaml down
```

## Recover a pending payment without a queue job

Start the [full Compose stack](#run-payment-lab-entirely-in-compose) and [create and fund a new test wallet](#create-and-fund-a-test-wallet). Use a fresh wallet with Rp150,000 so its ledger makes the result easy to verify. Keep the `issuer`, `wallet_id`, and `new_id` from the wallet setup.

From `payment-lab/`, insert one new payment directly into the Compose lab database. This simulates a successful payment insert followed by a failed enqueue. The recovery deadline is set to the current time so the test can run immediately.

```sh
lab="http://127.0.0.1:${PAYMENT_STACK_HTTP_PORT:-8081}/api"
payment_id=$(new_id)

docker compose -f compose.stack.yaml exec -T postgres \
  psql -U payment_lab -d payment_lab -v ON_ERROR_STOP=1 \
  -v payment_id="$payment_id" -v wallet_id="$wallet_id" <<'SQL'
INSERT INTO payments (id, wallet_id, amount, recover_after)
VALUES (:'payment_id', :'wallet_id', '100000.00', CURRENT_TIMESTAMP AT TIME ZONE 'UTC');
SQL
```

Wait for the scheduler's next minute tick or run one sweep immediately:

```sh
docker compose -f compose.stack.yaml exec -T scheduler \
  /app/payment-lab payments:recover
curl -fsS "$lab/payments/$payment_id" | jq
```

If the worker is still processing, repeat the GET. If the manual sweep reports `Queued 0`, the scheduler may already have claimed the row. Check the payment status and `docker compose -f compose.stack.yaml logs scheduler worker`.

Expect `succeeded` with an `operation_id`. Check that the issuer balance is Rp50,000 and its ledger has exactly one `PAYMENT` entry for `-100000.00` with the same operation ID.

```sh
curl -fsS "$issuer/wallets/$wallet_id" | jq '.data.balance'
curl -fsS "$issuer/wallets/$wallet_id/ledger" |
  jq '[.data.entries[] | select(.type == "PAYMENT") | {amount, operation_id}]'
```

## Inspect an accounting journal

After a successful payment, copy the `operation_id` from Payment Lab. In the Wallet Ledger MySQL database, run this query in DBeaver with your operation ID:

```sql
SELECT operation_id, currency, debit_account, credit_account, amount
FROM ledger_journals
WHERE operation_id = 'paste-your-operation-id';
```

Expect one row. For the Rp100,000 payment, the debit account is `wallet:<wallet_id>`, the credit account is `merchant_payable`, currency is `IDR`, and amount is `100000.00`. The amount applies to both sides. If the response-loss demo retries an operation, the same operation ID still has one journal. [Double-entry design](double-entry.md)
