CREATE TEMPORARY TABLE ledger_opening_check (
    valid TINYINT NOT NULL,
    CONSTRAINT chk_wallet_openings_reconcile CHECK (valid = 1)
) ENGINE=InnoDB;

START TRANSACTION;

INSERT INTO ledger_accounts (currency, code, wallet_id)
SELECT currency, CONCAT('wallet:', id), id FROM wallets
ON DUPLICATE KEY UPDATE code = ledger_accounts.code;

INSERT INTO ledger_accounts (currency, code)
SELECT DISTINCT w.currency, accounts.code
FROM wallets AS w
CROSS JOIN (
    SELECT 'funding_clearing' AS code
    UNION ALL SELECT 'merchant_payable'
    UNION ALL SELECT 'opening_clearing'
) AS accounts
WHERE TRUE
ON DUPLICATE KEY UPDATE code = ledger_accounts.code;

INSERT INTO ledger_journals (opening_wallet_id, currency, debit_account, credit_account, amount, created_at)
SELECT id, currency, 'opening_clearing', CONCAT('wallet:', id), balance, UTC_TIMESTAMP(6)
FROM wallets
WHERE balance > 0
ON DUPLICATE KEY UPDATE amount = ledger_journals.amount;

-- Fail the migration before committing if the opening snapshot is inconsistent.
INSERT INTO ledger_opening_check (valid)
SELECT NOT EXISTS (
    SELECT 1 FROM wallets AS w
    LEFT JOIN ledger_accounts AS a ON a.wallet_id = w.id AND a.currency = w.currency
    LEFT JOIN ledger_journals AS j ON j.opening_wallet_id = w.id
    WHERE a.wallet_id IS NULL OR w.balance <> COALESCE(j.amount, 0)
) AND NOT EXISTS (
    SELECT 1 FROM ledger_journals WHERE operation_id IS NOT NULL
);

COMMIT;

DROP TEMPORARY TABLE ledger_opening_check;
