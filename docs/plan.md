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

## Completed manual verification

- [x] [Recover a pending payment without a queue job](manual-testing.md#recover-a-pending-payment-without-a-queue-job).
- [x] [Settle two payments through the mock bank](manual-testing.md#settle-two-payments-through-the-mock-bank).
- [x] [Settle a batch asynchronously with a webhook](manual-testing.md#settle-a-batch-asynchronously-with-a-webhook).

## Showcase milestone

Make the existing payment-to-payout flow reproducible from a fresh checkout. Show how it handles a lost response without duplicating a debit or settlement journal.

- [x] **Root demo.** Add a single command from the repository root. Reuse `payment-lab/scripts/demo.py` for the issuer fault scenario and use the existing settlement CLI and mock bank for payout. Run with isolated Compose resources and synthetic data so the demo can run twice without touching the developer stack. Wait for readiness with bounded timeouts and exit nonzero when a check fails. Print the payment IDs, pending-to-settled transition, bank reference, and verified counts. Check one issuer debit per payment, one payout per batch, and one settlement journal.
- [x] **README quickstart.** Lead with one architecture diagram and the demo command, prerequisites, and expected output. Show the roles of the gateway, wallet issuer, and mock bank. Link to the existing flows and manual testing guide for details. Follow the quickstart on a fresh checkout before calling it ready.
- [x] **GitHub Actions.** Run both Go modules' tests and the existing MySQL integration and PostgreSQL feature suites against disposable databases. Ensure database-backed tests actually execute. Cover lost issuer response, scheduler recovery of a pending payment without a job, and payout callback redelivery after a committed journal. Keep a failed database test visible as a failed job.

The demo and both database-backed suites passed locally. The first hosted workflow run is pending publication.

## Reconciliation gate

- [x] Add [reconciled batch creation](settlement.md#reconciled-batch-creation). Reject the entire batch when an operation is absent, mismatched, or disagrees with the issuer journal.
- [x] Extend the showcase to generate a report from a partner CSV, hold a mismatch, and settle only the matched operation.

## Payment Lab framework conventions

Use these conventions when extending the Laravel Go payment service:

- Use Laravel's [Schema Builder](https://laravel.com/go/docs/schema) for payment schema definitions where it can express the same constraints and defaults. Preserve the migration path for existing PostgreSQL databases. Use a new migration for any schema change.
- Use the [Laravel Go payment model](https://laravel.com/go/docs/models) under `payment-lab/models/` for reads. Keep the builder upsert targeted at the payment ID and the status update guarded by the `pending` condition.
- Use [typed Laravel form validation](https://laravel.com/go/docs/validation) to report field errors at the HTTP boundary. Keep UUID and exact-decimal rules shared with the engine. Keep the response field names and status codes.
- Verify fresh installs and upgrades with existing payment rows and pending jobs. Run the feature tests and lost-response demo on PostgreSQL. A retried request must still produce one issuer debit, and a reused ID with a different amount must still return HTTP `409`.

## Recovery sweep

Add a PostgreSQL migration for the earliest recovery time, a `payments:recover` command, and a Laravel schedule that runs it every minute. The sweep claims a bounded batch of stale pending payments and dispatches the existing payment job with the original ID. Each claim moves the deadline forward atomically so overlapping sweeps cannot repeatedly enqueue that payment. If the command stops between claim and dispatch, the payment becomes eligible again when the deadline passes.

Verify that a pending payment with no job can be recovered, that a second sweep does not immediately enqueue it again, and that fresh and terminal payments are skipped.
