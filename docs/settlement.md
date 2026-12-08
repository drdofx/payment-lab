# Settlement v1 plan

Double-entry passed the manual checks. The manual recovery check is deferred. Use one simulated merchant, one currency per batch, and one payout per batch. Run settlement on demand with `go run ./cmd/settlement` in Wallet Ledger. The mock bank stores payout receipts in its own durable local directory so a committed result survives an interrupted response or a process restart. The batch keeps its original bank URL. Preserve the receipt directory for the lifetime of the lab database, including across restarts and database restores. A delayed attempt can still arrive after the batch is settled.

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
