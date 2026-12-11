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
lab=http://127.0.0.1:8081/api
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

Use the same shell as the wallet setup so `lab`, `wallet_id`, and `new_id` are available. Use this same snippet with the full Compose stack on port 8081.

```sh
submit_payment() {
  if [ -z "${lab:-}" ] || [ -z "${wallet_id:-}" ]; then
    echo 'Run the wallet setup in this terminal first.' >&2
    return 1
  fi

  jq -nc --arg wallet_id "$wallet_id" --arg amount "$2" \
    '{wallet_id: $wallet_id, amount: $amount}' |
  curl -sS -w '\nHTTP %{http_code}\n' "$lab/payments" \
    -H 'Accept: application/json' \
    -H 'Content-Type: application/json' \
    -H "Idempotency-Key: $1" \
    --data-binary @-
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

## Settle two payments through the mock bank

Upgrade Wallet Ledger to migration `7` and start its API. Use the payment flow above to top up a new IDR wallet with Rp300,000 and make two payments of Rp100,000 and Rp150,000. Copy the issuer operation IDs from the successful payment responses into `first_operation_id` and `second_operation_id`.

From `wallet-ledger/`, start the mock bank in its own terminal:

```sh
go run ./cmd/mock-bank -drop-first-response
```

In a second terminal in `wallet-ledger/`, copy `.env.example` to `.env` if it is missing. If you started the stack with custom MySQL settings, use those values in `.env`. Load the file and set the hostname to the published MySQL endpoint for the host-side CLI:

```sh
[ -f .env ] || cp .env.example .env
set -a
. ./.env
set +a
export MYSQL_HOST=127.0.0.1

batch_id=$(python3 -c 'import uuid; print(uuid.uuid4())')
go run ./cmd/settlement create "$batch_id" http://127.0.0.1:8083 \
  "$first_operation_id" "$second_operation_id"
go run ./cmd/settlement attempt "$batch_id"
go run ./cmd/settlement show "$batch_id"
```

The batch starts `pending` for `250000.00`. The first attempt exits with an unknown payout outcome. The bank has recorded one receipt under `mock-bank-data/<batch-id>.json`, while Wallet Ledger still shows `pending`.

Retry with the same bank address and data directory. You can restart the mock bank in between to check that it retains the payout result. Keep the receipt directory for the lifetime of the lab database, including across restores.

```sh
go run ./cmd/settlement attempt "$batch_id"
go run ./cmd/settlement show "$batch_id"
```

Expect `settled` with the original bank reference. Query Wallet Ledger MySQL in DBeaver with the batch ID:

```sql
SELECT settlement_batch_id, currency, debit_account, credit_account, amount
FROM ledger_journals
WHERE settlement_batch_id = 'paste-your-batch-id';
```

Expect one row debiting `merchant_payable` and crediting `funding_clearing` for `250000.00` IDR. The customer wallet still has Rp50,000 after the two original payments. A definitive rejection can be simulated with `-reject` on a new batch. Such a batch stays visible as `rejected` and retains its reserved payments for operator review.

## Settle a batch asynchronously with a webhook

Use two fresh successful payments and a new batch ID as above. Start with the Wallet Ledger API running without a webhook secret so you can observe the pending state before enabling delivery. From `wallet-ledger/`, start the mock bank:

```sh
export PAYOUT_WEBHOOK_SECRET="$(openssl rand -hex 32)"
go run ./cmd/mock-bank -callback-url http://127.0.0.1:8080/webhooks/payouts
```

Use your published Wallet Ledger port if it differs from 8080. In the settlement terminal, run `create`, `attempt`, and `show` as above. Expect `attempt` to succeed with status `pending` because the bank returned HTTP 202. The callback gets 404 while the route is disabled. The journal query above should return no rows for this batch.

Stop the mock bank with Ctrl+C. In its terminal, enable the Wallet Ledger webhook using the same exported secret, then restart the bank with the original data directory:

```sh
docker compose up -d --build api
go run ./cmd/mock-bank -callback-url http://127.0.0.1:8080/webhooks/payouts
```

The bank resumes delivery from disk without another `attempt`. Check that `show` returns `settled` with the reference from `mock-bank-data/<batch-id>.json`, the `.acked` file exists for that batch, and the journal query returns exactly one row. The integration test also drops the callback response after the journal commits and verifies that redelivery is acknowledged without another journal. Keep the mock bank directory for the life of the ledger database.

## Gate a settlement batch with reconciliation

Keep the Payment Lab Compose stack and Wallet Ledger running. Create a fresh IDR wallet with Rp150,000, then submit two new payments for Rp100,000 and Rp10,000. Wait for both payments to be `succeeded` and copy their issuer `operation_id` values from the GET responses. Use payments that have never been included in a settlement batch.

From `payment-lab/`, create a CSV that agrees with the first payment and deliberately understates the second by Rp100. Replace the two placeholders:

```sh
matched_operation_id='PASTE_RP100000_OPERATION_ID'
mismatched_operation_id='PASTE_RP10000_OPERATION_ID'
work_dir=$(mktemp -d)
printf 'operation_id,amount,currency\n%s,100000.00,IDR\n%s,9900.00,IDR\n' \
  "$matched_operation_id" "$mismatched_operation_id" > "$work_dir/partner.csv"

docker compose -f compose.stack.yaml run --rm --no-deps -T \
  payment-api payments:reconcile /dev/stdin IDR \
  < "$work_dir/partner.csv" > "$work_dir/report.json"

jq --arg a "$matched_operation_id" --arg b "$mismatched_operation_id" \
  '.[] | select(.operation_id == $a or .operation_id == $b) | {operation_id, status}' \
  "$work_dir/report.json"
```

Expect `matched` for Rp100,000 and `mismatch` for Rp10,000. Older payments can appear as `missing_partner` because this test CSV contains only the two new payments.

In the same terminal, switch to `wallet-ledger/` and load the host-side MySQL environment as in the [settlement walkthrough](#settle-two-payments-through-the-mock-bank). Start the mock bank separately on port 8083. Try to include both operations:

```sh
batch_id=$(python3 -c 'import uuid; print(uuid.uuid4())')
bank_url=http://127.0.0.1:8083
go run ./cmd/settlement create-reconciled "$work_dir/report.json" "$batch_id" "$bank_url" \
  "$matched_operation_id" "$mismatched_operation_id"
go run ./cmd/settlement show "$batch_id"
```

Expect creation to fail with the mismatched operation ID and `held: reconciliation status "mismatch"`. The `show` command should report that no batch exists. Submit just the matched operation with the same batch ID:

```sh
go run ./cmd/settlement create-reconciled "$work_dir/report.json" "$batch_id" "$bank_url" \
  "$matched_operation_id"
go run ./cmd/settlement attempt "$batch_id"
go run ./cmd/settlement show "$batch_id"
```

Expect a batch total of `100000.00` IDR. With the mock bank in synchronous mode it settles on receipt. With webhook mode, wait for the signed callback and repeat `show`. Run the journal query from the settlement walkthrough and confirm exactly one Rp100,000 settlement journal. The Rp10,000 payment remains outside settlement, and the wallet stays at Rp40,000 after both original debits.
