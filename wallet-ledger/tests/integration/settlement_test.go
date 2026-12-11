//go:build integration

package integration_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mockbank"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mysql"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
	application "github.com/drdofx/payment-lab/wallet-ledger/internal/application/wallet"
	domain "github.com/drdofx/payment-lab/wallet-ledger/internal/domain/wallet"
	"github.com/google/uuid"
)

func TestSettlementRecoversCommittedPayoutAndFailedFinalization(t *testing.T) {
	db, services := setup(t)
	ctx := t.Context()
	directory := t.TempDir()
	bankHandler, err := mockbank.NewHandler(directory, false, true)
	if err != nil {
		t.Fatal(err)
	}
	bank := httptest.NewServer(bankHandler)
	defer bank.Close()
	wallet := createWallet(t, services, "settlement", "create-settlement")
	mutateAmount(t, services.TopUp, wallet, "300000", "fund-settlement", application.OperationTopUp)
	a := settlementPayment(t, services, wallet, "100000", "settlement-first")
	b := settlementPayment(t, services, wallet, "150000", "settlement-second")
	repo := mysql.NewSettlementRepository(db)
	id := uuid.NewString()
	batch, err := repo.Create(ctx, id, bank.URL, []string{a, b})
	if err != nil || batch.Amount != "250000.00" || batch.Status != settlement.Pending {
		t.Fatalf("batch: %+v %v", batch, err)
	}
	if replay, err := repo.Create(ctx, id, bank.URL, []string{b, a}); err != nil || replay != batch {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	if _, err := repo.Create(ctx, id, bank.URL, []string{a}); err == nil {
		t.Fatal("accepted changed membership")
	}
	if _, err := repo.Create(ctx, uuid.NewString(), bank.URL, []string{a}); err == nil {
		t.Fatal("accepted a payment in two batches")
	}
	if _, err := settlement.Payout(ctx, repo, id, mockbank.Send); err == nil {
		t.Fatal("expected a lost response")
	}
	raw, err := os.ReadFile(filepath.Join(directory, id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt settlement.Receipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	assertSettlementState(t, repo, id, settlement.Pending, db, 0)

	// Fail the status update after the settlement journal insert.
	if _, err := db.Exec(`ALTER TABLE settlement_batches ADD CONSTRAINT block_finalization CHECK (status <> 'settled')`); err != nil {
		t.Fatal(err)
	}
	if _, err := settlement.Payout(ctx, repo, id, mockbank.Send); err == nil {
		t.Fatal("expected finalization failure")
	}
	assertSettlementState(t, repo, id, settlement.Pending, db, 0)
	if _, err := db.Exec(`ALTER TABLE settlement_batches DROP CHECK block_finalization`); err != nil {
		t.Fatal(err)
	}

	type attemptResult struct {
		batch settlement.Batch
		err   error
	}
	results := make(chan attemptResult, 2)
	for range 2 {
		go func() {
			paid, err := settlement.Payout(ctx, repo, id, mockbank.Send)
			results <- attemptResult{paid, err}
		}()
	}
	for range 2 {
		result := <-results
		if result.err != nil || result.batch.Status != settlement.Settled || result.batch.BankReference != receipt.Reference {
			t.Fatalf("payout: %+v", result)
		}
	}
	assertSettlementState(t, repo, id, settlement.Settled, db, 1)
	files, err := filepath.Glob(filepath.Join(directory, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("mock payouts: %v %v", files, err)
	}
	changed := batch
	changed.Amount = "1.00"
	if _, err := mockbank.Send(ctx, changed); err == nil {
		t.Fatal("mock bank allowed changed input")
	}
	var debit, credit, amount string
	if err := db.QueryRow(`SELECT debit_account,credit_account,amount FROM ledger_journals WHERE settlement_batch_id=?`, id).Scan(&debit, &credit, &amount); err != nil ||
		debit != "merchant_payable" || credit != "funding_clearing" || amount != "250000.00" {
		t.Fatalf("journal %s %s %s %v", debit, credit, amount, err)
	}
	assertWalletState(t, db, wallet, "50000.00", "50000.00", 3)
}

func TestSettlementUpgradeRejectsMixedCurrenciesAndLeavesRejectedPayable(t *testing.T) {
	db := openTestDB(t)
	resetSchema(t, db, "000007")
	services := newServices(db)
	ctx := t.Context()
	handler, err := mockbank.NewHandler(t.TempDir(), true, false)
	if err != nil {
		t.Fatal(err)
	}
	bank := httptest.NewServer(handler)
	defer bank.Close()
	usd := createWallet(t, services, "settlement-usd", "create-usd")
	idrCurrency, _ := domain.ParseCurrency("IDR")
	response, err := services.CreateWallet(ctx, application.CreateWalletCommand{Meta: meta(application.OperationCreateWallet, "create-idr"), OwnerID: "settlement-idr", Currency: idrCurrency})
	if err != nil || response.Status != 201 {
		t.Fatalf("wallet: %s %v", response.Body, err)
	}
	var body struct {
		Data struct {
			WalletID string `json:"wallet_id"`
		}
	}
	if err := json.Unmarshal(response.Body, &body); err != nil {
		t.Fatal(err)
	}
	idr := body.Data.WalletID
	mutateAmount(t, services.TopUp, usd, "100", "fund-usd", application.OperationTopUp)
	mutateAmount(t, services.TopUp, idr, "100", "fund-idr", application.OperationTopUp)
	a := settlementPayment(t, services, usd, "10", "pay-usd")
	b := settlementPayment(t, services, idr, "10", "pay-idr")
	applyMigration(t, db, "000007_add_settlement_batches.up.sql")
	repo := mysql.NewSettlementRepository(db)
	id := uuid.NewString()
	if _, err := repo.Create(ctx, id, bank.URL, []string{a, b}); err == nil {
		t.Fatal("accepted mixed currencies")
	}
	if _, err := repo.Create(ctx, id, bank.URL, []string{a}); err != nil {
		t.Fatal(err)
	}
	if _, err := settlement.Payout(ctx, repo, id, mockbank.Send); err != nil {
		t.Fatal(err)
	}
	assertSettlementState(t, repo, id, settlement.Rejected, db, 0)
}

func settlementPayment(t *testing.T, services *application.Services, wallet, amount, key string) string {
	t.Helper()
	money, err := domain.ParseMoney(amount)
	if err != nil {
		t.Fatal(err)
	}
	response, err := services.Pay(t.Context(), application.AmountCommand{Meta: meta(application.OperationPayment, key), WalletID: wallet, Amount: money})
	if err != nil || response.Status != 200 {
		t.Fatalf("payment: %s %v", response.Body, err)
	}
	var body struct {
		Data struct {
			OperationID string `json:"operation_id"`
		}
	}
	if err := json.Unmarshal(response.Body, &body); err != nil {
		t.Fatal(err)
	}
	return body.Data.OperationID
}

func assertSettlementState(t *testing.T, repo *mysql.SettlementRepository, id, status string, db *sql.DB, wantJournals int) {
	t.Helper()
	batch, err := repo.Get(t.Context(), id)
	if err != nil || batch.Status != status {
		t.Fatalf("batch: %+v %v", batch, err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM ledger_journals WHERE settlement_batch_id=?", id).Scan(&count); err != nil || count != wantJournals {
		t.Fatalf("settlement journals: %d %v", count, err)
	}
}

func TestReconciledSettlementRejectsEntireBatch(t *testing.T) {
	db, services := setup(t)
	wallet := createWallet(t, services, "reconciled", "create-reconciled")
	mutateAmount(t, services.TopUp, wallet, "200", "fund-reconciled", application.OperationTopUp)
	matched := settlementPayment(t, services, wallet, "100", "matched-payment")
	mismatched := settlementPayment(t, services, wallet, "50", "mismatched-payment")
	report, err := settlement.ReadReconciliation(strings.NewReader(fmt.Sprintf(`[
	  {"operation_id":%q,"status":"matched","lab":{"amount":"100.00","currency":"USD"},"partner":{"amount":"100.00","currency":"USD"}},
	  {"operation_id":%q,"status":"mismatch","lab":{"amount":"50.00","currency":"USD"},"partner":{"amount":"49.00","currency":"USD"}}
	]`, matched, mismatched)))
	if err != nil {
		t.Fatal(err)
	}
	repo := mysql.NewSettlementRepository(db)
	id := uuid.NewString()
	const bankURL = "http://127.0.0.1:8083"
	if _, err := repo.CreateReconciled(t.Context(), id, bankURL, []string{matched, mismatched}, report); err == nil || !strings.Contains(err.Error(), "held") {
		t.Fatalf("expected mismatch rejection, got %v", err)
	}
	if _, err := repo.Get(t.Context(), id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rejecting a batch should not persist it: %v", err)
	}
	batch, err := repo.CreateReconciled(t.Context(), id, bankURL, []string{matched}, report)
	if err != nil || batch.Amount != "100.00" {
		t.Fatalf("batch: %+v, %v", batch, err)
	}
	if _, err := repo.CreateReconciled(t.Context(), id, bankURL, []string{matched}, settlement.ReconciliationReport{}); err == nil {
		t.Fatal("accepted replay with missing reconciliation evidence")
	}
	if replay, err := repo.CreateReconciled(t.Context(), id, bankURL, []string{matched}, report); err != nil || replay != batch {
		t.Fatalf("batch replay: %+v, %v", replay, err)
	}
}
