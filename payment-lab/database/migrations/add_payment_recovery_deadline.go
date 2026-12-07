package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func addPaymentRecoveryDeadline(ctx context.Context) error {
	return schema.Alter(ctx, "payments", func(table *schema.Blueprint) {
		table.Timestamp("recover_after").Default(db.Raw("(CURRENT_TIMESTAMP AT TIME ZONE 'UTC') + INTERVAL '1 minute'"))
		table.Index("status", "recover_after", "id")
	})
}
