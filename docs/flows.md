# Payment lab flows

The **issuer** is the institution or service that provides the customer's payment instrument and decides whether to authorize a payment against it. A card issuer typically provides the card. In this lab, **wallet-ledger plays the issuer** because it provides the wallet, holds its balance, and executes the debit. The merchant submits the payment. Payment Lab tracks the request and its outcome.

## Components and data movement

```mermaid
flowchart LR
    Merchant["Merchant client"]
    API["Laravel Go API"]
    Worker["Laravel Go queue worker"]
    LabDB[("Payment Lab PostgreSQL<br/>Payments and queue jobs")]
    Issuer["wallet-ledger issuer API"]
    IssuerDB[("Issuer MySQL<br/>Wallet balances, operations, and ledger")]

    Merchant -->|"POST payment with wallet ID, amount, and idempotency key"| API
    Merchant -->|"GET payment status by payment ID"| API
    API -->|"Store payment, then enqueue its ID"| LabDB
    LabDB -->|"Pending job and stored payment input"| Worker
    Worker -->|"POST wallet debit using the same idempotency key"| Issuer
    Issuer -->|"Check balance and commit operation, balance, and ledger entry"| IssuerDB
    Issuer -->|"Debit result and issuer operation ID on success"| Worker
    Worker -->|"Record final status and issuer result"| LabDB
```

| Data | Stored by | Role |
| --- | --- | --- |
| Payment ID | Payment Lab | The merchant's `Idempotency-Key`. Also sent to wallet-ledger as the issuer idempotency key. |
| Wallet ID and amount | Payment Lab | The input reused on each attempt. Amount is stored as an exact decimal string. The issuer wallet determines currency. |
| Queue job | Payment Lab | Carries the payment ID. The worker reloads the input from the payment record. |
| Wallet balance, ledger entry, and operation result | wallet-ledger | The issuer commits these together. The saved result lets it replay a debit safely. |
| Issuer operation ID | wallet-ledger, then Payment Lab on success | Identifies the debit at the issuer and links it back to the payment. |

In the demo, the customer's wallet balance changes from Rp150,000 to Rp50,000, with one Rp100,000 debit in the issuer ledger. The lab has no merchant payout or settlement step.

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

A definitive business rejection, such as insufficient balance, ends in `declined`. A timeout leaves the outcome unknown and the payment `pending`. Payment persistence and queue dispatch are separate writes. If dispatch fails or retries run out, resubmit the same ID, wallet, and amount to queue the pending payment again.

## Planned reconciliation flow

```mermaid
flowchart LR
    Lab["Payment Lab records"]
    CSV["Partner CSV"]
    Match["Match by issuer operation ID<br/>Compare amount and currency"]
    Report["Report matches, missing records, and mismatches"]

    Lab --> Match
    CSV --> Match
    Match --> Report
```

For the first recon scenario, use one currency and configure it for that run. Current Payment Lab records have the amount and issuer operation ID. The CSV format and how to supply the local currency for comparison are part of the [reconciliation milestone](plan.md).
