//go:build integration

package integration_test

import (
	"context"
	"testing"

	application "github.com/drdofx/payment-lab/wallet-ledger/internal/application/wallet"
	domain "github.com/drdofx/payment-lab/wallet-ledger/internal/domain/wallet"
)

func TestJournalPostingAndReplay(t *testing.T) {
	db, services := setup(t)
	a := createWallet(t, services, "journals-a", "create-journals-a")
	b := createWallet(t, services, "journals-b", "create-journals-b")
	mutateAmount(t, services.TopUp, a, "150000", "journal-topup", application.OperationTopUp)
	amount, _ := domain.ParseMoney("25000")
	transfer, err := services.Transfer(context.Background(), application.TransferCommand{
		Meta: meta(application.OperationTransfer, "journal-transfer"), SourceWalletID: a, DestinationWalletID: b, Amount: amount,
	})
	if err != nil || transfer.Status != 200 {
		t.Fatalf("transfer: %+v, %v", transfer, err)
	}

	mutateAmount(t, services.Pay, a, "100000", "journal-pay", application.OperationPayment)
	mutateAmount(t, services.Pay, a, "100000", "journal-pay", application.OperationPayment)
	assertWalletState(t, db, a, "25000.00", "25000.00", 3)
	assertWalletState(t, db, b, "25000.00", "25000.00", 1)
	for _, want := range []struct{ key, debit, credit, amount string }{
		{"journal-topup", "funding_clearing", "wallet:" + a, "150000.00"},
		{"journal-transfer", "wallet:" + a, "wallet:" + b, "25000.00"},
		{"journal-pay", "wallet:" + a, "merchant_payable", "100000.00"},
	} {
		var currency, debit, credit, amount string
		err := db.QueryRow(`SELECT j.currency,j.debit_account,j.credit_account,j.amount
   FROM ledger_journals j JOIN operations o ON o.id = j.operation_id WHERE o.idempotency_key = ?`, want.key).
			Scan(&currency, &debit, &credit, &amount)
		if err != nil || currency != "USD" || debit != want.debit || credit != want.credit || amount != want.amount {
			t.Fatalf("%s journal: %s %s %s %s, %v", want.key, currency, debit, credit, amount, err)
		}
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM ledger_journals").Scan(&count); err != nil || count != 3 {
		t.Fatalf("journal count=%d error=%v", count, err)
	}
}

func TestJournalFailureRollsBackWalletAndReplayRecord(t *testing.T) {
	db, services := setup(t)
	id := createWallet(t, services, "journal-failure", "create-journal-failure")
	mutateAmount(t, services.TopUp, id, "50", "fund-journal-failure", application.OperationTopUp)
	if _, err := db.Exec(`DELETE FROM ledger_accounts WHERE currency='USD' AND code='merchant_payable'`); err != nil {
		t.Fatal(err)
	}
	amount, _ := domain.ParseMoney("10")
	_, err := services.Pay(context.Background(), application.AmountCommand{
		Meta: meta(application.OperationPayment, "journal-failure-pay"), WalletID: id, Amount: amount,
	})
	if err == nil {
		t.Fatal("pay unexpectedly succeeded with no merchant account")
	}
	assertWalletState(t, db, id, "50.00", "50.00", 1)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM operations WHERE idempotency_key = 'journal-failure-pay'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed operation count=%d, error=%v", count, err)
	}
}

func TestOpeningBalancesUpgradeExistingWallets(t *testing.T) {
	db := openTestDB(t)
	resetSchema(t, db, "000005")
	if _, err := db.Exec(`INSERT INTO wallets (id, owner_id, currency, balance, status, created_at, updated_at) VALUES
  ('old-active','old-active','USD',100,'ACTIVE',UTC_TIMESTAMP(),UTC_TIMESTAMP()),
  ('old-suspended','old-suspended','IDR',250,'SUSPENDED',UTC_TIMESTAMP(),UTC_TIMESTAMP()),
  ('old-zero','old-zero','USD',0,'ACTIVE',UTC_TIMESTAMP(),UTC_TIMESTAMP())`); err != nil {
		t.Fatal(err)
	}

	historical := meta(application.OperationPayment, "legacy-pay")
	if _, err := db.Exec(`INSERT INTO operations (id,idempotency_key,request_hash,operation_type,response_status,response_body,created_at)
  VALUES ('legacy-operation',?,?,'PAYMENT',200,?,UTC_TIMESTAMP())`,
		historical.IdempotencyKey, historical.RequestHash[:], `{"data":{"operation_id":"legacy-operation","balance":"100.00"}}`); err != nil {
		t.Fatal(err)
	}
	applyMigration(t, db, "000005_create_double_entry_ledger.up.sql")
	applyMigration(t, db, "000006_post_opening_balances.up.sql")
	applyMigration(t, db, "000006_post_opening_balances.up.sql")
	for _, want := range []struct{ wallet, currency, amount string }{
		{"old-active", "USD", "100.00"},
		{"old-suspended", "IDR", "250.00"},
		{"old-zero", "USD", "0.00"},
	} {
		var currency, amount string
		err := db.QueryRow(`SELECT a.currency,CAST(COALESCE(j.amount,0.00) AS CHAR)
   FROM ledger_accounts a LEFT JOIN ledger_journals j ON j.opening_wallet_id=a.wallet_id
   WHERE a.wallet_id=?`, want.wallet).Scan(&currency, &amount)
		if err != nil || currency != want.currency || amount != want.amount {
			t.Fatalf("opening %s: %s %s, %v", want.wallet, currency, amount, err)
		}
	}
	services := newServices(db)
	amount, _ := domain.ParseMoney("10")
	replay, err := services.Pay(context.Background(), application.AmountCommand{Meta: historical, WalletID: "old-active", Amount: amount})
	if err != nil || replay.Status != 200 || !replay.Replayed {
		t.Fatalf("legacy replay: %+v, %v", replay, err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM ledger_journals").Scan(&count); err != nil || count != 2 {
		t.Fatalf("opening journal count=%d, error=%v", count, err)
	}
	mutateAmount(t, services.Pay, "old-active", "10", "post-cutover-pay", application.OperationPayment)
	var balance, net string
	if err := db.QueryRow(`SELECT CAST(balance AS CHAR), CAST(
   (SELECT SUM(CASE WHEN credit_account='wallet:old-active' THEN amount ELSE -amount END)
    FROM ledger_journals WHERE debit_account='wallet:old-active' OR credit_account='wallet:old-active') AS CHAR)
   FROM wallets WHERE id='old-active'`).Scan(&balance, &net); err != nil || balance != "90.00" || balance != net {
		t.Fatalf("post cutover balance=%s journal net=%s error=%v", balance, net, err)
	}
}
