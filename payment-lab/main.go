package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/queue"
	"github.com/drdofx/payment-lab/payment-lab/internal/payment"
)

func main() {
	env := config.ReadEnv(".")
	path, err := filepath.Abs(env.String("PAYMENT_DB", "payments.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	engine, err := payment.Open(context.Background(), path, env.String("ISSUER_URL", "http://127.0.0.1:8080"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer engine.Close()
	laravel.Run(application(path, engine))
}

func application(path string, engine *payment.Engine) laravel.Options {
	return laravel.Options{
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.Server.Host = "127.0.0.1"
			cfg.Database = config.Database{Connection: config.Connection{URL: "sqlite:" + path}}
			cfg.Queue.Default = "database"
		},
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: []db.Migration{{Name: "0001_create_queue_tables", Run: queue.CreateTables}},
		Routes:     laravel.Routes{Health: "/up", API: paymentRoutes},
		Jobs:       []any{processPayment{}},
		Services:   func(*config.Env, *laravel.App) any { return engine },
	}
}
