CREATE TABLE settlement_batches (
    id CHAR(36) NOT NULL,
    request_hash BINARY(32) NOT NULL,
    bank_url VARCHAR(2048) NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    currency CHAR(3) NOT NULL,
    amount DECIMAL(20,2) NOT NULL,
    bank_reference VARCHAR(128) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uq_settlement_batch_currency (id, currency),
    CONSTRAINT chk_settlement_amount CHECK (amount > 0),
    CONSTRAINT chk_settlement_currency CHECK (currency REGEXP '^[A-Z]{3}$'),
    CONSTRAINT chk_settlement_state CHECK (
        (status = 'pending' AND bank_reference = '')
        OR (status IN ('settled', 'rejected') AND bank_reference <> '')
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE settlement_items (
    operation_id CHAR(36) NOT NULL,
    batch_id CHAR(36) NOT NULL,
    PRIMARY KEY (operation_id),
    CONSTRAINT fk_settlement_item_operation FOREIGN KEY (operation_id) REFERENCES ledger_journals (operation_id),
    CONSTRAINT fk_settlement_item_batch FOREIGN KEY (batch_id) REFERENCES settlement_batches (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE ledger_journals
    ADD COLUMN settlement_batch_id CHAR(36) NULL,
    ADD UNIQUE KEY uq_journal_settlement_batch (settlement_batch_id),
    ADD CONSTRAINT fk_journal_settlement_batch FOREIGN KEY (settlement_batch_id, currency) REFERENCES settlement_batches (id, currency),
    DROP CHECK chk_ledger_journal_source,
    ADD CONSTRAINT chk_ledger_journal_source CHECK (
        (operation_id IS NOT NULL AND opening_wallet_id IS NULL AND settlement_batch_id IS NULL
            AND debit_account <> 'opening_clearing' AND credit_account <> 'opening_clearing')
        OR (operation_id IS NULL AND opening_wallet_id IS NOT NULL AND settlement_batch_id IS NULL
            AND debit_account = 'opening_clearing' AND credit_account = CONCAT('wallet:', opening_wallet_id))
        OR (operation_id IS NULL AND opening_wallet_id IS NULL AND settlement_batch_id IS NOT NULL
            AND debit_account = 'merchant_payable' AND credit_account = 'funding_clearing')
    );
