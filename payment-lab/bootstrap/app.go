package bootstrap

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/drdofx/payment-lab/payment-lab/database/migrations"
	"github.com/drdofx/payment-lab/payment-lab/jobs"
	"github.com/drdofx/payment-lab/payment-lab/routes"
	"github.com/drdofx/payment-lab/payment-lab/services"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure:  configure,
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Routes:     laravel.Routes{Health: "/up", API: routes.API},
		Jobs:       jobs.All,
		Services:   laravel.BuildServices(services.New),
	}
}

func configure(cfg *config.Config, env *config.Env) {
	path := env.Value("PAYMENT_DB", "payments.db", paymentPath)
	cfg.Server.Host = "127.0.0.1"
	cfg.Database = config.Database{Connection: config.Connection{URL: "sqlite:" + path}}
	cfg.Queue.Default = "database"
}

func paymentPath(path string) (string, error) {
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") || strings.ContainsAny(path, "?#") {
		return "", fmt.Errorf("isn't an ordinary filesystem path")
	}
	return filepath.Abs(path)
}
