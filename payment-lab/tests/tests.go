package tests

import (
	"testing"

	"github.com/drdofx/payment-lab/payment-lab/bootstrap"
	"go.laravel.com/laraveltest"
)

func New(t testing.TB, options ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	return laraveltest.New(t, bootstrap.Options(), append([]laraveltest.Option{laraveltest.RefreshDatabase}, options...)...)
}
