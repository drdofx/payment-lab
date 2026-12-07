ALTER TABLE wallets ADD UNIQUE KEY uq_wallets_id_currency (id, currency);

CREATE TABLE ledger_accounts (
    currency CHAR(3) NOT NULL,
    code VARCHAR(43) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    wallet_id CHAR(36) NULL,
    PRIMARY KEY (currency, code),
    UNIQUE KEY uq_ledger_accounts_wallet (wallet_id),
    CONSTRAINT fk_ledger_account_wallet FOREIGN KEY (wallet_id, currency) REFERENCES wallets (id, currency),
    CONSTRAINT chk_ledger_account_currency CHECK (currency REGEXP '^[A-Z]{3}$'),
    CONSTRAINT chk_ledger_account_code CHECK (
        (wallet_id IS NULL AND code IN ('funding_clearing', 'merchant_payable', 'opening_clearing'))
        OR (wallet_id IS NOT NULL AND code = CONCAT('wallet:', wallet_id))
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ledger_journals (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    operation_id CHAR(36) NULL,
    opening_wallet_id CHAR(36) NULL,
    currency CHAR(3) NOT NULL,
    debit_account VARCHAR(43) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    credit_account VARCHAR(43) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    amount DECIMAL(20,2) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_ledger_journals_operation (operation_id),
    UNIQUE KEY uq_ledger_journals_opening_wallet (opening_wallet_id),
    CONSTRAINT fk_ledger_journal_operation FOREIGN KEY (operation_id) REFERENCES operations (id),
    CONSTRAINT fk_ledger_journal_opening_wallet FOREIGN KEY (opening_wallet_id, currency) REFERENCES wallets (id, currency),
    CONSTRAINT fk_ledger_journal_debit_account FOREIGN KEY (currency, debit_account) REFERENCES ledger_accounts (currency, code),
    CONSTRAINT fk_ledger_journal_credit_account FOREIGN KEY (currency, credit_account) REFERENCES ledger_accounts (currency, code),
    CONSTRAINT chk_ledger_journal_amount CHECK (amount > 0),
    CONSTRAINT chk_ledger_journal_distinct_accounts CHECK (debit_account <> credit_account),
    CONSTRAINT chk_ledger_journal_source CHECK (
        (operation_id IS NOT NULL AND opening_wallet_id IS NULL
            AND debit_account <> 'opening_clearing' AND credit_account <> 'opening_clearing')
        OR (operation_id IS NULL AND opening_wallet_id IS NOT NULL
            AND debit_account = 'opening_clearing' AND credit_account = CONCAT('wallet:', opening_wallet_id))
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
