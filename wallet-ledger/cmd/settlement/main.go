package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"time"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mockbank"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mysql"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/platform/config"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if !(len(args) >= 4 && args[0] == "create" || len(args) >= 5 && args[0] == "create-reconciled" || len(args) == 2 && (args[0] == "attempt" || args[0] == "show")) {
		return errors.New("usage: settlement create BATCH_ID BANK_URL OPERATION_ID... | create-reconciled REPORT BATCH_ID BANK_URL OPERATION_ID... | attempt BATCH_ID | show BATCH_ID")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := sql.Open("mysql", cfg.DatabaseDSN)
	if err != nil {
		return err
	}
	defer db.Close()
	repo := mysql.NewSettlementRepository(db)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var batch settlement.Batch
	switch args[0] {
	case "create":
		batch, err = repo.Create(ctx, args[1], args[2], args[3:])
	case "create-reconciled":
		file, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer file.Close()
		report, err := settlement.ReadReconciliation(file)
		if err != nil {
			return err
		}
		batch, err = repo.CreateReconciled(ctx, args[2], args[3], args[4:], report)
		if err != nil {
			return err
		}
	case "attempt":
		batch, err = settlement.Payout(ctx, repo, args[1], mockbank.Send)
	case "show":
		batch, err = repo.Get(ctx, args[1])
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(batch)
}
