# Payment lab flows

The merchant submits a payment to **Payment Lab**, the payment gateway. The gateway tracks the request and asks **Wallet Ledger**, the e-wallet issuer, to debit the customer. The issuer owns the wallet balance, checks whether the debit can proceed, and commits the debit and journal together. The gateway records the outcome for the merchant.

## Components and data movement

```mermaid
flowchart TB
    Merchant["Merchant client"]
    API["Payment gateway API"]
    LabDB[("Payment Lab PostgreSQL<br/>Payments and queue jobs")]
    Worker["Laravel Go queue worker"]
    Issuer["Wallet Ledger API"]
    IssuerDB[("Issuer MySQL<br/>Balances, operations, and ledger")]

    Merchant <-->|"Submit or check payment"| API
    API <-->|"Store or read payment"| LabDB
    LabDB <-->|"Job input and final status"| Worker
    Worker <-->|"Debit request and result"| Issuer
    Issuer <-->|"Commit debit or replay result"| IssuerDB
```

| Data | Stored by | Role |
| --- | --- | --- |
| Payment ID | Payment Lab | The merchant's `Idempotency-Key`. Also sent to wallet-ledger as the issuer idempotency key. |
| Wallet ID and amount | Payment Lab | The input reused on each attempt. Amount is stored as an exact decimal string. The issuer wallet determines currency. |
| Queue job | Payment Lab | Carries the payment ID. The worker reloads the input from the payment record. |
| Wallet balance, double-entry journal, and operation result | wallet-ledger | The issuer commits these together. The saved result lets it replay a debit safely. |
| Issuer operation ID | wallet-ledger, then Payment Lab on success | Identifies the debit at the issuer and links it back to the payment. |

In the demo, the customer's wallet balance changes from Rp150,000 to Rp50,000, with one Rp100,000 debit in the issuer ledger. This demo ends at the wallet debit. The settlement flow below starts from successful issuer payment journals.

## Response lost after commit

```mermaid
sequenceDiagram
    actor M as Merchant
    participant A as Laravel Go API
    participant D as Payment Lab PostgreSQL
    participant W1 as First worker
    participant I as wallet-ledger
    participant W2 as Next worker

    M->>A: POST /api/payments with key K
    A->>D: Persist payment K as pending
    A->>D: Enqueue job for K
    A-->>M: 202 Accepted
    W1->>D: Reserve job and load payment K
    W1->>I: Debit Rp100,000 with key K
    Note over I: Commit debit and save result for K
    I--xW1: Response dropped by demo proxy
    W1->>D: Release job for retry after backoff
    Note over D: Payment stays pending
    W2->>D: Reserve retry and reload payment K
    W2->>I: Request the same debit with key K
    I-->>W2: Replay stored success and original operation ID
    W2->>D: Mark payment succeeded
    M->>A: GET /api/payments/K
    A-->>M: succeeded with issuer operation ID
```

A definitive business rejection, such as insufficient balance, ends in `declined`. A timeout leaves the outcome unknown and the payment `pending`. Payment persistence and queue dispatch are separate writes. If dispatch fails or retries run out, the scheduler can requeue a stale pending payment with the original ID. Resubmitting the same ID, wallet, and amount also queues it again.

## CSV reconciliation flow

```mermaid
flowchart LR
    Lab["Successful Payment Lab records"]
    CSV["Partner CSV"]
    Match["Match by issuer operation ID<br/>Compare amount and currency"]
    Report["Report matches, missing records, and mismatches"]

    Lab --> Match
    CSV --> Match
    Match --> Report
```

The Laravel command compares the complete partner snapshot against all successful payments in the lab database. Pass one local currency per run. The report shows the values from each side where present. [Manual testing guide](manual-testing.md#reconcile-a-partner-snapshot)

## Merchant settlement flow

The operator passes eligible issuer operation IDs to the Wallet Ledger CLI. MySQL stores the batch total and reserves each payment journal for one batch. The batch ID is the idempotency key for the mock bank payout. When the operator uses `create-reconciled`, the CLI also reads the gateway CSV reconciliation report and checks every requested operation against its issuer journal before reserving the batch.

```mermaid
sequenceDiagram
    participant CLI as Settlement CLI
    participant DB as Wallet Ledger MySQL
    participant B as Mock bank
    participant API as Wallet Ledger API
    CLI->>DB: Create batch from issuer payment journals
    CLI->>B: Request payout with batch ID
    Note over B: Persist receipt and callback intent
    B-->>CLI: 202 Accepted
    Note over CLI,DB: Batch remains pending
    B->>API: POST /webhooks/payouts with signed receipt
    API->>DB: Verify batch and finalize in one transaction
    DB-->>API: Commit status and journal on success
    API-->>B: 204 No Content
```

In synchronous mode the bank returns the receipt in the payout response and the CLI finalizes it. In webhook mode the bank resends the same receipt if it misses the acknowledgement. Wallet Ledger acknowledges a matching replay without posting another journal.

A successful settlement debits `merchant_payable` and credits `funding_clearing`. Customer balances stay the same after payout because the original payments already debited them. A rejected payout leaves the amount payable. [Settlement spec](settlement.md) · [Manual webhook test](manual-testing.md#settle-a-batch-asynchronously-with-a-webhook)
