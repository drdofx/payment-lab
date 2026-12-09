# Implementation plan

- [x] Prove recovery with a file-backed database and a fake HTTP issuer that commits then drops the response.
- [x] Implement the SQLite engine and wallet-ledger adapter. Verify recovery, conflicting inputs, malformed responses, and issuer binding.
- [x] Boot the service with Laravel Go, register payment routes and the payment job, and use the framework's migration and worker commands.
- [x] Verify the Laravel HTTP routes and rerun the lost-response demo with the real wallet-ledger API and MySQL.
- [x] Align the Laravel app layout with the framework conventions and verify existing SQLite data and queued jobs survive the update.
- [x] Switch the payment service and database queue to PostgreSQL. Verify the recovery demo and document manual testing.
- [x] Align Payment Lab's schema, model reads, and form validation with Laravel Go before starting reconciliation. Verified on fresh PostgreSQL and with a job queued by the previous version.
- [x] Reconcile a partner CSV snapshot against successful payments by issuer operation ID. Report matches, missing records on either side, and amount or currency mismatches. Verify repeatable output.
- [x] Run the Payment Lab API, worker, and migrations in Compose. Verified startup on a fresh database and a payment-to-reconciliation run.
- [x] Schedule a bounded recovery sweep for stale pending payments. Verify orphaned payments can be requeued and replay the original issuer operation.
- [x] Draft the [double-entry design](double-entry.md) for top-up, transfer, payment, and existing wallet balances.
- [x] Implement balanced journals and the opening balance cutover in Wallet Ledger. Verify atomic posting, one journal per idempotent operation, and repeatable opening balances.
- [x] Draft the [settlement v1 plan](settlement.md) for one merchant, a batch, and an idempotent mock payout.
- [x] Complete the manual double-entry check.
- [x] Implement and verify settlement v1 against a persistent mock bank.
- [x] Simulate [asynchronous settlement with a signed webhook](settlement.md#asynchronous-payout-webhook) and verify redelivery after a lost acknowledgement.

## Pending manual verification

- [ ] [Recover a pending payment without a queue job](manual-testing.md#recover-a-pending-payment-without-a-queue-job).
- [ ] [Settle two payments through the mock bank](manual-testing.md#settle-two-payments-through-the-mock-bank).
- [ ] [Settle a batch asynchronously with a webhook](manual-testing.md#settle-a-batch-asynchronously-with-a-webhook).

## Payment Lab framework conventions

Use these conventions when extending the Laravel Go payment service:

- Use Laravel's [Schema Builder](https://laravel.com/go/docs/schema) for payment schema definitions where it can express the same constraints and defaults. Preserve the migration path for existing PostgreSQL databases. Use a new migration for any schema change.
- Use the [Laravel Go payment model](https://laravel.com/go/docs/models) under `payment-lab/models/` for reads. Keep the builder upsert targeted at the payment ID and the status update guarded by the `pending` condition.
- Use [typed Laravel form validation](https://laravel.com/go/docs/validation) to report field errors at the HTTP boundary. Keep UUID and exact-decimal rules shared with the engine. Keep the response field names and status codes.
- Verify fresh installs and upgrades with existing payment rows and pending jobs. Run the feature tests and lost-response demo on PostgreSQL. A retried request must still produce one issuer debit, and a reused ID with a different amount must still return HTTP `409`.

## Recovery sweep

Add a PostgreSQL migration for the earliest recovery time, a `payments:recover` command, and a Laravel schedule that runs it every minute. The sweep claims a bounded batch of stale pending payments and dispatches the existing payment job with the original ID. Each claim moves the deadline forward atomically so overlapping sweeps cannot repeatedly enqueue that payment. If the command stops between claim and dispatch, the payment becomes eligible again when the deadline passes.

Verify that a pending payment with no job can be recovered, that a second sweep does not immediately enqueue it again, and that fresh and terminal payments are skipped.
