package bootstrap

import (
	"context"

	"github.com/drdofx/payment-lab/payment-lab/commands"
	"github.com/drdofx/payment-lab/payment-lab/database/migrations"
	"github.com/drdofx/payment-lab/payment-lab/jobs"
	"github.com/drdofx/payment-lab/payment-lab/routes"
	"github.com/drdofx/payment-lab/payment-lab/services"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/schedule"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure:  configure,
		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Routes:     laravel.Routes{Health: "/up", API: routes.API},
		Jobs:       jobs.All,
		Commands:   commands.All,
		Services:   laravel.BuildServices(services.New),
		Schedule: func(_ context.Context, s *schedule.Schedule) {
			s.Command("payments:recover").EveryMinute()
		},
	}
}

func configure(cfg *config.Config, _ *config.Env) {
	cfg.Server.Host = "127.0.0.1"
	cfg.Queue.Default = "database"
}
