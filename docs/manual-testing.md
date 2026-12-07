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

Open a second terminal in `payment-lab/` and run `go run . queue:work`. The API and worker read the same `DATABASE_URL` and `ISSUER_URL`.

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
