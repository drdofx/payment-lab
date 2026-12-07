package migrations

import (
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

var All = []db.Migration{
	{Name: "0001_create_queue_tables", Run: queue.CreateTables},
	{Name: "0002_create_payment_tables", Run: createPaymentTables},
	{Name: "0003_add_payment_recovery_deadline", Run: addPaymentRecoveryDeadline},
}
