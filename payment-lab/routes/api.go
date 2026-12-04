package routes

import (
	"github.com/drdofx/payment-lab/payment-lab/handlers/payments"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

func API(route *routing.Router, _ *config.Config) {
	route.Post("/payments", payments.Store)
	route.Get("/payments/{id}", payments.Show)
}
