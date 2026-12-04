package migrations

import (
	"context"

	"go.laravel.com/db"
)

func createPaymentTables(ctx context.Context) error {
	// Earlier versions created these tables at startup.
	if _, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS payments (
   id TEXT PRIMARY KEY,
   wallet_id TEXT NOT NULL,
   amount TEXT NOT NULL,
   status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','succeeded','declined')),
   operation_id TEXT NOT NULL DEFAULT '',
   decline_code TEXT NOT NULL DEFAULT ''
 )`); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS issuer_binding (
   id INTEGER PRIMARY KEY CHECK (id = 1),
   url TEXT NOT NULL
 )`)
	return err
}
