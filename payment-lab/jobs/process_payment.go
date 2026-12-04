package jobs

import (
	"context"
	"time"

	"github.com/drdofx/payment-lab/payment-lab/services"
	"go.laravel.com/queue"
)

type ProcessPayment struct {
	ID string `json:"id"`
}

func (j ProcessPayment) Handle(ctx context.Context) error {
	_, err := services.From(ctx).Payments.Process(ctx, j.ID)
	return err
}

func (ProcessPayment) JobName() string {
	// Jobs written before the package move already carry this name.
	return "main.processPayment"
}

func (ProcessPayment) JobOptions() queue.Options {
	return queue.Options{Tries: 3, Backoff: []time.Duration{2 * time.Second}}
}
