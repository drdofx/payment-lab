package commands

import (
	"context"
	"encoding/json"
	"os"

	"github.com/drdofx/payment-lab/payment-lab/reconciliation"
	"go.laravel.com"
	"go.laravel.com/console"
)

type ReconcilePayments struct{}

func (ReconcilePayments) Name() string { return "payments:reconcile" }

func (ReconcilePayments) Description() string {
	return "Compare a partner CSV snapshot with successful payments"
}

func (ReconcilePayments) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "csv", Description: "Path to the partner snapshot", Required: true},
		{Name: "currency", Description: "Currency of the local payment snapshot", Required: true},
	}
}

func (ReconcilePayments) Run(ctx context.Context, c *console.Console) error {
	file, err := os.Open(c.Args[0])
	if err != nil {
		return err
	}
	defer file.Close()
	report, err := reconciliation.Compare(ctx, file, c.Args[1])
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(c.Stdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
