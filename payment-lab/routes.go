package main

import (
	"database/sql"
	"errors"
	"net/http"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/queue"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"github.com/drdofx/payment-lab/payment-lab/internal/payment"
)

type paymentInput struct {
	WalletID string `json:"wallet_id"`
	Amount   string `json:"amount"`
}

func paymentRoutes(routes *routing.Router, _ *config.Config) {
	routes.Post("/payments", submitPayment)
	routes.Get("/payments/{id}", showPayment)
}

func submitPayment(r *web.Request) *web.Response {
	input, err := r.JSON[paymentInput]()
	if err != nil {
		return web.Fail(err)
	}
	engine := laravel.ServicesOf[*payment.Engine](r)
	p, err := engine.Submit(r, r.Header.Get("Idempotency-Key"), input.WalletID, input.Amount)
	switch {
	case errors.Is(err, payment.ErrInvalidInput):
		return web.Abortf(http.StatusUnprocessableEntity, "%v", err)
	case errors.Is(err, payment.ErrConflict):
		return web.Abortf(http.StatusConflict, "%v", err)
	case err != nil:
		return web.Fail(err)
	}
	if p.Status != "pending" {
		return web.JSON(p)
	}
	if _, err := queue.Dispatch(r, processPayment{ID: p.ID}); err != nil {
		return web.Fail(err)
	}
	return web.JSON(p).WithStatus(http.StatusAccepted)
}

func showPayment(r *web.Request) *web.Response {
	engine := laravel.ServicesOf[*payment.Engine](r)
	p, err := engine.Get(r, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(p)
}
