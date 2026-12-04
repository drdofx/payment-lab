package main

import (
	"context"
	"time"

	"go.laravel.com"
	"go.laravel.com/queue"
	"github.com/drdofx/payment-lab/payment-lab/internal/payment"
)

type processPayment struct {
	ID string `json:"id"`
}

func (j processPayment) Handle(ctx context.Context) error {
	_, err := laravel.ServicesOf[*payment.Engine](ctx).Process(ctx, j.ID)
	return err
}

func (processPayment) JobOptions() queue.Options {
	return queue.Options{Tries: 3, Backoff: []time.Duration{2 * time.Second}}
}
