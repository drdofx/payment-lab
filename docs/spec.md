# Payment engine

Simulate a merchant debit against the wallet-ledger issuer. A payment ID is a UUID generated once by the merchant and reused for retries. The engine persists that ID, wallet ID and canonical decimal amount before contacting the issuer. The payment ID is also the issuer idempotency key.

- A repeated ID with the same input returns or resumes the existing payment. Different input for that ID is rejected.
- An issuer success with an operation ID records a terminal success. A recognized business rejection records a terminal decline.
- A missing, malformed or unexpected issuer response leaves the payment pending. A subsequent processing pass uses the original input and key.
- Acceptance case: an issuer commits a debit, drops its response, and returns the stored operation on replay. A new engine process recovers the pending payment and the issuer records exactly one debit.

The Laravel Go service exposes POST /api/payments with an Idempotency-Key header and GET /api/payments/{id}. Submission returns 202 while pending or 200 for an existing terminal result. A key reused with different input returns 409. The service targets one issuer per database. Use one currency per scenario, determined by the issuer wallet. PostgreSQL holds the payment state and Laravel Go queue. The database is bound to the issuer URL and assumes the issuer preserves its idempotency records.

Queue dispatch follows payment persistence as a separate write. A failed enqueue leaves a recoverable pending payment. Resubmitting an identical pending payment queues it again. Laravel’s built-in worker processes jobs whose retry delay has elapsed. A killed worker's reserved job becomes eligible after the queue lease expires.

CSV reconciliation and upgrading wallet-ledger to double-entry are separate milestones.
