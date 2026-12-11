package mysql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
	domain "github.com/drdofx/payment-lab/wallet-ledger/internal/domain/wallet"
)

const batchQuery = `SELECT id, bank_url, status, currency, amount, bank_reference FROM settlement_batches WHERE id=?`

type SettlementRepository struct{ db *sql.DB }

func NewSettlementRepository(db *sql.DB) *SettlementRepository { return &SettlementRepository{db: db} }

func scanBatch(row rowScanner) (settlement.Batch, error) {
	var b settlement.Batch
	err := row.Scan(&b.ID, &b.BankURL, &b.Status, &b.Currency, &b.Amount, &b.BankReference)
	return b, err
}

func (r *SettlementRepository) Get(ctx context.Context, id string) (settlement.Batch, error) {
	if !settlement.ValidID(id) {
		return settlement.Batch{}, errors.New("batch ID must be a canonical UUID")
	}
	return scanBatch(r.db.QueryRowContext(ctx, batchQuery, id))
}

func (r *SettlementRepository) Create(ctx context.Context, id, bankURL string, operationIDs []string) (settlement.Batch, error) {
	return r.create(ctx, id, bankURL, operationIDs, nil)
}

func (r *SettlementRepository) CreateReconciled(ctx context.Context, id, bankURL string, operationIDs []string, report settlement.ReconciliationReport) (settlement.Batch, error) {
	if report == nil {
		return settlement.Batch{}, errors.New("provide a reconciliation report")
	}
	return r.create(ctx, id, bankURL, operationIDs, report)
}

func (r *SettlementRepository) create(ctx context.Context, id, bankURL string, operationIDs []string, report settlement.ReconciliationReport) (settlement.Batch, error) {
	if !settlement.ValidID(id) || len(operationIDs) == 0 {
		return settlement.Batch{}, errors.New("provide a batch UUID and at least one payment operation ID")
	}
	bankURL, err := settlement.ParseBankURL(bankURL)
	if err != nil {
		return settlement.Batch{}, err
	}
	ids := slices.Clone(operationIDs)
	slices.Sort(ids)
	for i, operation := range ids {
		if !settlement.ValidID(operation) || (i > 0 && operation == ids[i-1]) {
			return settlement.Batch{}, errors.New("payment operation IDs must be distinct canonical UUIDs")
		}
	}
	digest := sha256.Sum256([]byte(bankURL + "\n" + strings.Join(ids, "\n")))
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return settlement.Batch{}, err
	}
	defer tx.Rollback()
	var stored []byte
	err = tx.QueryRowContext(ctx, `SELECT request_hash FROM settlement_batches WHERE id=? FOR UPDATE`, id).Scan(&stored)
	alreadyCreated := err == nil
	if alreadyCreated {
		if !bytes.Equal(stored, digest[:]) {
			return settlement.Batch{}, errors.New("batch ID already used for different input")
		}
		if report == nil {
			return scanBatch(tx.QueryRowContext(ctx, batchQuery, id))
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return settlement.Batch{}, err
	}
	total := domain.ZeroMoney()
	var currency string
	for _, operation := range ids {
		var amount, operationCurrency string
		err := tx.QueryRowContext(ctx, `SELECT j.amount,j.currency FROM ledger_journals j
   JOIN operations o ON o.id=j.operation_id
   WHERE j.operation_id=? AND o.operation_type='PAYMENT' AND o.response_status=200 AND j.credit_account='merchant_payable'`, operation).
			Scan(&amount, &operationCurrency)
		if err != nil {
			return settlement.Batch{}, fmt.Errorf("payment %s is unavailable for settlement: %w", operation, err)
		}
		if currency != "" && currency != operationCurrency {
			return settlement.Batch{}, errors.New("payments must have the same currency")
		}
		currency = operationCurrency
		money, err := domain.MoneyFromStored(amount)
		if err != nil {
			return settlement.Batch{}, err
		}
		if report != nil {
			if err := report.RequireMatch(operation, money.String(), operationCurrency); err != nil {
				return settlement.Batch{}, err
			}
		}
		total = total.Add(money)
	}
	if alreadyCreated {
		return scanBatch(tx.QueryRowContext(ctx, batchQuery, id))
	}
	if _, err := domain.MoneyFromStored(total.String()); err != nil {
		return settlement.Batch{}, fmt.Errorf("batch total: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settlement_batches (id,request_hash,bank_url,currency,amount)
  VALUES (?,?,?,?,?)`, id, digest[:], bankURL, currency, total.String())
	if isDuplicateKey(err) {
		// A concurrent creator committed the same batch ID while this transaction was reading journals.
		if err := tx.Rollback(); err != nil {
			return settlement.Batch{}, err
		}
		if err := r.db.QueryRowContext(ctx, `SELECT request_hash FROM settlement_batches WHERE id=?`, id).Scan(&stored); err != nil {
			return settlement.Batch{}, err
		}
		if !bytes.Equal(stored, digest[:]) {
			return settlement.Batch{}, errors.New("batch ID already used for different input")
		}
		return r.Get(ctx, id)
	}
	if err != nil {
		return settlement.Batch{}, err
	}
	for _, operation := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settlement_items(operation_id,batch_id) VALUES (?,?)`, operation, id); err != nil {
			if isDuplicateKey(err) {
				return settlement.Batch{}, fmt.Errorf("payment %s is already assigned to a settlement batch", operation)
			}
			return settlement.Batch{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return settlement.Batch{}, err
	}
	return r.Get(ctx, id)
}

func (r *SettlementRepository) Finalize(ctx context.Context, id string, receipt settlement.Receipt) (settlement.Batch, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return settlement.Batch{}, err
	}
	defer tx.Rollback()
	batch, err := scanBatch(tx.QueryRowContext(ctx, batchQuery+" FOR UPDATE", id))
	if err != nil {
		return batch, err
	}
	if !settlement.Matches(batch, receipt) {
		return batch, settlement.ErrConflictingReceipt
	}
	if batch.Status != settlement.Pending {
		if batch.Status != receipt.Status || batch.BankReference != receipt.Reference {
			return batch, settlement.ErrConflictingReceipt
		}
		return batch, nil
	}
	if receipt.Status == settlement.Settled {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ledger_journals
   (settlement_batch_id,currency,debit_account,credit_account,amount,created_at)
   VALUES (?,?,?,?,?,UTC_TIMESTAMP(6))`, id, batch.Currency, domain.MerchantPayable, domain.FundingClearing, batch.Amount); err != nil {
			return batch, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settlement_batches SET status=?,bank_reference=? WHERE id=?`, receipt.Status, receipt.Reference, id); err != nil {
		return batch, err
	}
	if err := tx.Commit(); err != nil {
		return batch, err
	}
	batch.Status, batch.BankReference = receipt.Status, receipt.Reference
	return batch, nil
}
