# Wallet Ledger double-entry design

Record balanced journal entries for top-up, same-currency transfer, and payment. Payment Lab continues to use the current issuer HTTP API and operation IDs. The first version tracks amounts owed to merchants. Payout, settlement, and refunds are later operations.

## Accounts and postings

Use the wallet operator's accounting perspective. Wallet balances are liabilities, since the operator owes those funds to customers. Give each wallet a liability account, and create a funding clearing account, a merchant payable account, and an opening balance clearing account per currency. The existing payment API has no merchant ID, so the payable account represents the aggregate lab merchant balance for that currency.

| Event | Debit | Credit |
| --- | --- | --- |
| Funded top-up | Funding clearing | Customer wallet liability |
| Same-currency wallet transfer | Sender wallet liability | Recipient wallet liability |
| Successful wallet payment | Customer wallet liability | Merchant payable |
| Opening balance for an existing wallet | Opening balance clearing | Customer wallet liability |

A top-up represents funding accepted by the simulator. The funding clearing balance models that accepted funding within the simulator. The opening balance clearing account records the converted liability without making assumptions about historical cash or merchant settlements. Merchant payable starts at zero and covers payments posted after cutover.

Example in IDR. Top up wallet A by 150,000, transfer 25,000 from A to B, then pay 100,000 from A. A and B each end at 25,000, and merchant payable is 100,000. Funding clearing has a debit balance of 150,000, which equals total wallet liabilities plus merchant payable in this scenario.

## Storage and posting

Two viable approaches are to reconstruct journals from every historical wallet movement or to keep the existing history and introduce opening journals at cutover. Choose opening journals. The current payment history records only the wallet side and carries no merchant identifier or settlement state. An opening journal gives the new ledger a clear starting point using the balances the issuer already has.

For the first version, store one append-only journal row with a debit account, a credit account, a currency, and one positive exact-decimal amount. These operations each have exactly two legs. Composite foreign keys from each account reference and the journal currency keep both accounts in the same currency. A check requires the accounts to differ. This shape makes the two sides equal by construction. Enforce one liability account per wallet and one operator account per purpose and currency. Keep the existing wallet movement table as the source for the current wallet history API.

A journal for a live operation has a unique foreign key to its existing operation ID. An opening journal instead has a unique link to its wallet. The schema requires exactly one of those two references. Register each new wallet liability account in the wallet creation transaction. A new zero-balance wallet needs no journal. Register funding clearing and merchant payable accounts idempotently when creating wallets. The migration also creates opening clearing accounts for existing currencies. The application must have no update/delete path for posted journals.

Top-up, transfer, and payment append their journal inside the existing MySQL transaction alongside wallet balance changes, compatibility history, and the stored operation response. A journal failure rolls back the entire operation. The existing idempotency reservation ensures a replay returns the stored response without repeating those writes. A decline or wallet status change creates no journal because it moves no money. Preserve the existing transfer lock ordering.

## Opening balances and cutover

1. Add the account and journal tables with a forward migration. Pause issuer writes while opening balances are recorded and the new writer version is activated.
2. Establish a liability account for every existing wallet and operator accounts for the currencies in use. Migration `000006` posts one balanced opening journal per wallet whose balance is nonzero. Zero wallets need only the account.
3. Check that each wallet's credit-minus-debit balance in the new journal equals its existing `wallets.balance`. Re-running the opening step on the same cutover snapshot must leave journal counts and amounts unchanged. Do not rerun the opening snapshot after writes resume.
4. Start the new issuer. Leave old wallet history, operation IDs, and idempotency results in place. A retry of an operation that committed before cutover returns its original result. Its balance effect is already represented by the opening journal.

Treat reconciliation failure during cutover as a deployment blocker. Once the new writer is accepting transactions, deploying an older writer would let it change balances without posting journals. The recovery path is to stop writes and fix the journal-aware writer before resuming.

## Acceptance checks

- Top-up, transfer, and payment each create a journal with the expected accounts and exactly equal debit and credit amounts in the same currency.
- Declines, status changes, and retried operations create no additional journal. Concurrent retries and the existing lost-response demo still yield a single debit and one journal for that operation ID.
- If either the wallet or journal write fails, no part of the operation commits. Existing wallet responses and wallet ledger pagination continue to work.
- Upgrade a database containing active and suspended wallets, including a zero-balance wallet and multiple currencies. Validate the opening journals against existing balances, verify repeatability before resuming writes, and run at least one new operation after cutover.
