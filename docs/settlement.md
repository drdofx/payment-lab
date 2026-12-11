# Merchant settlement spec

Use one simulated merchant, one currency per batch, and one payout per batch. Run settlement on demand with `go run ./cmd/settlement` in Wallet Ledger. The mock bank stores payout receipts in its own durable local directory so a committed result survives an interrupted response or a process restart. The batch keeps its original bank URL. Preserve the receipt directory for the lifetime of the lab database, including across restarts and database restores. A delayed attempt can still arrive after the batch is settled.

## Batch and payout

1. Create a batch from an explicit list of issuer payment operation IDs. Accept only live payment journals that credit `merchant_payable` in the same currency. Opening balances and older payments without a journal are outside the eligible set.
2. In one MySQL transaction, persist the batch, its exact-decimal total, and its items before making a bank request. Enforce unique membership per payment operation ID across batches. An identical batch ID and membership can be replayed. Reject changed membership for the same ID or a total outside the supported money range.
3. Send the batch ID to the mock bank as the payout idempotency key. Each attempt uses the same merchant, amount, and currency. On a timeout, connection loss, or unverifiable response, leave the batch pending. Retry using the original key so a transfer that already committed returns the same bank receipt.
4. On confirmed success, verify the receipt matches the intended payout. In one MySQL transaction, insert one settlement journal and store the receipt and settled status. Debit `merchant_payable` and credit `funding_clearing` to represent the simulated outgoing funds. Leave customer balances and the original payment journals intact.
5. On a definitive bank rejection, record the rejection and keep the amount payable. Keep the failed batch and its membership visible for operator review. Automated reassignment of rejected payments is deferred.

The settlement journal needs its own unique batch reference. Extend the journal origin check in a new migration to allow exactly one origin among a wallet operation, an opening wallet, and a settlement batch. The existing payment reconciliation report continues to compare payment records. Settlement status changes only on a verified bank receipt. [Manual testing](manual-testing.md#settle-two-payments-through-the-mock-bank)

## Implementation sequence

- [x] Add MySQL storage for settlement batches and items and a unique settlement journal reference. Use existing transaction boundaries and exact-money types.
- [x] Add a durable mock bank and a stable payout request and receipt contract. Test replay of a committed payout and rejection of the same key with changed input.
- [x] Add operator commands to create a batch, attempt or retry its payout, and inspect its state. Guard finalization so concurrent attempts can record only one settlement journal.
- [x] Add integration coverage and a manual walkthrough from payment to batch, payout, and journal verification.

## Acceptance checks

- Batch two eligible IDR payments of Rp100,000 and Rp150,000. Confirm the original customer debits, Rp250,000 payable, one outgoing payout, and one balanced settlement journal with Rp250,000 debited from payable.
- Drop the first response after the mock bank commits. Verify the batch stays pending and payable remains unchanged. Retry the same batch and confirm the same bank receipt, one transfer, and one settlement journal.
- Fail after receiving a successful bank receipt and before finalization commits. Retry the batch and confirm it can settle without sending a second transfer.
- Reject overlapping batches, incompatible currencies, and a conflicting replay of a batch ID. A definitive bank rejection leaves payable unchanged and posts no settlement journal.
- Verify the existing payment API, pending-payment recovery, and CSV reconciliation still work.

## Asynchronous payout webhook

Async delivery is an opt-in mode of the mock bank. Operators keep using the same settlement commands. The lab configures one callback URL and a shared secret on the bank and Wallet Ledger API. Use synthetic payouts only.

- [x] Extend the bank client and settlement service to recognize HTTP `202 Accepted` as acceptance without a terminal receipt. Persist the mock bank's result and callback intent atomically in one receipt file before returning 202. The batch stays pending and payable stays unchanged. Retrying the same request reuses the original bank reference and result.
- [x] Add `POST /webhooks/payouts` to the Wallet Ledger API. Sign the raw JSON receipt with HMAC-SHA256 and check the signature in constant time before processing. Reuse the settlement service's receipt validation and repository transaction. Check batch ID, merchant, amount, currency and outcome. A matching replay returns 2xx after commit. Invalid signatures, unknown batches and conflicting receipts leave the ledger unchanged.
- [x] Deliver callbacks from the persisted records with backoff until acknowledged. Resume unacknowledged deliveries when the mock bank restarts. Reuse the same receipt on redelivery. Mark a delivery acknowledged only after a 2xx response.
- [x] Add an integration test and manual walkthrough. Verify that 202 leaves the batch pending, a signed success posts one journal, and a signed rejection leaves the amount payable. Drop the first callback response after the journal commits, then verify redelivery returns 2xx and produces no second payout or journal. Cover invalid signatures, conflicting receipts and a bank restart with an unacknowledged callback.

Start the mock bank with `-callback-url` to enable async mode. Set `PAYOUT_WEBHOOK_SECRET` on both the bank and Wallet Ledger API. See the [manual walkthrough](manual-testing.md#settle-a-batch-asynchronously-with-a-webhook).

Batch creation and the initial payout attempt stay operator-triggered. Automated batch scheduling is outside this milestone.

## Reconciled batch creation

Run `payments:reconcile` against the partner CSV and save the JSON report. Pass it to Wallet Ledger with `settlement create-reconciled REPORT BATCH_ID BANK_URL OPERATION_ID...`. Every requested operation needs one `matched` finding, with both sides agreeing with the issuer journal's amount and currency. A missing or conflicting operation rejects the whole batch before any payment is reserved. The CLI reports the operation ID and why it was held. Use the same batch ID to retry the corrected selection if creation was rejected.

The report is a trusted operator input for this lab. Retain it with the partner snapshot if you need to reproduce the decision. This mode checks eligibility at batch creation. The original `create` command remains available for the standalone settlement walkthrough and performs issuer-journal checks. The root showcase uses `create-reconciled`. [Manual gate walkthrough](manual-testing.md#gate-a-settlement-batch-with-reconciliation)
