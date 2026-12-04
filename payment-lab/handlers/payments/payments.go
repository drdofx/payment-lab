package payments

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/drdofx/payment-lab/payment-lab/jobs"
	"github.com/drdofx/payment-lab/payment-lab/payment"
	"github.com/drdofx/payment-lab/payment-lab/services"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type paymentInput struct {
	WalletID string `json:"wallet_id"`
	Amount   string `json:"amount"`
}

func (input *paymentInput) Rules() validation.Rules {
	return validation.For(input,
		rule.Field(&input.WalletID, rule.Required),
		rule.Field(&input.Amount, rule.Required),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[paymentInput]()
	if err != nil {
		return web.Fail(err)
	}
	engine := services.From(r).Payments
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
	if _, err := queue.Dispatch(r, jobs.ProcessPayment{ID: p.ID}); err != nil {
		return web.Fail(err)
	}
	return web.JSON(p).WithStatus(http.StatusAccepted)
}

func Show(r *web.Request) *web.Response {
	engine := services.From(r).Payments
	p, err := engine.Get(r, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(p)
}
