package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPaymentTables(ctx context.Context) error {
	if err := schema.Create(ctx, "payments", func(table *schema.Blueprint) {
		table.Text("id").Primary()
		table.Text("wallet_id")
		table.Text("amount")
		table.Text("status").Default("pending")
		table.Text("operation_id").Default("")
		table.Text("decline_code").Default("")
		table.Check("payments_status_check", "status IN ('pending','succeeded','declined')")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "issuer_binding", func(table *schema.Blueprint) {
		table.Integer("id").Primary()
		table.Text("url")
		table.Check("issuer_binding_id_check", "id = 1")
	})
}
