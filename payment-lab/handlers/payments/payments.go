package payments

import (
	"context"
	"errors"
	"net/http"

	"github.com/drdofx/payment-lab/payment-lab/jobs"
	"github.com/drdofx/payment-lab/payment-lab/payment"
	"github.com/drdofx/payment-lab/payment-lab/services"
	"go.laravel.com/db"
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
		rule.Field(&input.WalletID, rule.Bail, rule.Required, rule.Func(func(_ context.Context, field validation.Field) error {
			if !payment.ValidID(field.String()) {
				return field.Fail("wallet ID must be a lowercase UUID")
			}
			return nil
		})),
		rule.Field(&input.Amount, rule.Bail, rule.Required, rule.Func(func(_ context.Context, field validation.Field) error {
			if _, err := payment.NormalizeAmount(field.String()); err != nil {
				return field.Fail(err.Error())
			}
			return nil
		})),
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
	if db.IsNotFound(err) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(p)
}
