# Payment engine

The Payment Lab gateway accepts merchant payment requests and tracks their outcome. Wallet Ledger, the e-wallet issuer, checks the customer balance and posts the debit and accounting journal. A payment ID is a UUID generated once by the merchant and reused for retries. The engine persists that ID, wallet ID and canonical decimal amount before contacting the issuer. The payment ID is also the issuer idempotency key.

- A repeated ID with the same input returns or resumes the existing payment. Different input for that ID is rejected.
- An issuer success with an operation ID records a terminal success. A recognized business rejection records a terminal decline.
- A missing, malformed or unexpected issuer response leaves the payment pending. A subsequent processing pass uses the original input and key.
- Acceptance case: an issuer commits a debit, drops its response, and returns the stored operation on replay. A new engine process recovers the pending payment and the issuer records exactly one debit.

The Laravel Go service exposes POST /api/payments with an Idempotency-Key header and GET /api/payments/{id}. Submission returns 202 while pending or 200 for an existing terminal result. A key reused with different input returns 409. The service targets one issuer per database. Use one currency per scenario, determined by the issuer wallet. PostgreSQL holds the payment state and Laravel Go queue. The database is bound to the issuer URL and assumes the issuer preserves its idempotency records.

Queue dispatch follows payment persistence as a separate write. A failed enqueue leaves a recoverable pending payment. Resubmitting an identical pending payment queues it again. Laravel’s built-in worker processes jobs whose retry delay has elapsed. A killed worker's reserved job becomes eligible after the queue lease expires.

The Laravel scheduler runs `payments:recover` every minute. Payments become eligible after one minute. A sweep claims up to 100 due pending payments and moves each claimed deadline five minutes forward before dispatch. This also lets a later sweep retry after a failed dispatch or a stopped scheduler. The normal job may still be queued during a backlog. Both attempts use the original issuer key, and only a pending payment can move to a terminal state.

The reconciliation command compares a complete partner CSV snapshot against all successful payments by issuer operation ID. It compares exact decimal amounts and uses the supplied currency for the lab side because payment records have no currency field. The command reports matches, mismatches, and missing records on either side. It writes JSON to stdout in operation ID order and rejects duplicate operation IDs or invalid input. An unchanged snapshot and unchanged successful payments produce the same report.


## Wallet ledger and settlement

Wallet Ledger commits successful wallet debits and their double-entry journals in MySQL. A payment debits the customer's wallet liability and credits merchant payable. Use the issuer operation ID to find the payment journal when creating a settlement batch. See the [double-entry design](double-entry.md).

Settlement is operator-triggered in Wallet Ledger. Each batch reserves eligible issuer payment journals for one currency. The mock bank uses the batch ID as the payout idempotency key. A verified successful receipt posts one settlement journal and records the bank reference. In async mode the payout request returns HTTP `202` and a signed callback carries the terminal result. See the [settlement spec](settlement.md) for receipt validation, replay behavior, and rejection handling.

The CSV reconciliation command compares payment records. It uses the issuer payment operation ID. The [reconciled batch command](settlement.md#reconciled-batch-creation) can require a matching report row before allocating an operation to a payout batch.
