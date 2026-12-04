package services

import (
	"context"
	"net/url"

	"github.com/drdofx/payment-lab/payment-lab/payment"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
)

type Services struct {
	Payments *payment.Engine
}

func New(env *config.Env, app *laravel.App) Services {
	issuer := env.Value("ISSUER_URL", &url.URL{Scheme: "http", Host: "127.0.0.1:8080"}, payment.ParseIssuerURL)
	conn := db.From(app.Context(context.Background()))
	return Services{Payments: payment.New(conn, issuer)}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
