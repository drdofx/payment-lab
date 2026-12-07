package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/drdofx/payment-lab/payment-lab/tests"
	"go.laravel.com/db"
)

func TestReconcileSnapshot(t *testing.T) {
	app := tests.New(t)
	ctx := app.Context()
	if err := db.Table("payments").Insert(ctx,
		db.Values{"id": "p1", "wallet_id": "w", "amount": "100.00", "status": "succeeded", "operation_id": "op-matched"},
		db.Values{"id": "p2", "wallet_id": "w", "amount": "20.00", "status": "succeeded", "operation_id": "op-missing-partner"},
		db.Values{"id": "p3", "wallet_id": "w", "amount": "30.00", "status": "succeeded", "operation_id": "op-amount-mismatch"},
		db.Values{"id": "p4", "wallet_id": "w", "amount": "40.00", "status": "succeeded", "operation_id": "op-currency-mismatch"},
		db.Values{"id": "p5", "wallet_id": "w", "amount": "50.00", "status": "pending", "operation_id": ""},
	); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join("testdata", "partner.csv")
	args := []string{"payments:reconcile", fixture, "IDR"}
	first := app.CommandArgs(args).AssertSuccessful().Stdout
	second := app.CommandArgs(args).AssertSuccessful().Stdout
	if first != second {
		t.Fatal("report changed on rerun")
	}
	var rows []struct {
		OperationID string `json:"operation_id"`
		Status      string `json:"status"`
	}
	if err := json.Unmarshal([]byte(first), &rows); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		OperationID string
		Status      string
	}{
		{"op-amount-mismatch", "mismatch"},
		{"op-currency-mismatch", "mismatch"},
		{"op-matched", "matched"},
		{"op-missing-lab", "missing_lab"},
		{"op-missing-partner", "missing_partner"},
	}
	if len(rows) != len(want) {
		t.Fatalf("report: %s", first)
	}
	for i, expected := range want {
		if rows[i].OperationID != expected.OperationID || rows[i].Status != expected.Status {
			t.Fatalf("report: %s", first)
		}
	}
}

func TestReconcileRejectsInvalidPartnerRows(t *testing.T) {
	app := tests.New(t)
	for _, scenario := range []struct {
		rows    string
		message string
	}{
		{"op,10,IDR\nop,20,IDR\n", "duplicate operation ID"},
		{"op,10.005,IDR\n", "two decimal digits"},
		{"op,10,idr\n", "three-letter uppercase code"},
		{"\xff,10,IDR\n", "invalid operation ID"},
	} {
		file := filepath.Join(t.TempDir(), "partner.csv")
		if err := os.WriteFile(file, []byte("operation_id,amount,currency\n"+scenario.rows), 0600); err != nil {
			t.Fatal(err)
		}
		result := app.CommandArgs([]string{"payments:reconcile", file, "IDR"}).
			AssertFailed().AssertErrorOutputContains(scenario.message)
		if result.Stdout != "" {
			t.Fatal(result.Stdout)
		}
	}
}
