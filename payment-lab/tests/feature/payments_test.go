package feature_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/drdofx/payment-lab/payment-lab/tests"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queue"
)

func TestPaymentRoutesAndWorker(t *testing.T) {
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"error":{"code":"INSUFFICIENT_BALANCE"}}`)
	}))
	defer issuer.Close()
	app := tests.New(t, laraveltest.Env(map[string]string{"ISSUER_URL": issuer.URL}))
	const id = "648289d2-cc89-42de-b534-876e549d0440"
	const wallet = "c3c15799-3cd2-46b5-aa6c-e88313d01c7e"
	client := app.WithHeader("Idempotency-Key", id)
	route := "/api/payments"
	client.Get(route + "/" + id).AssertStatus(404)
	client.PostJSON(route, map[string]string{"wallet_id": wallet}).AssertStatus(422).AssertInvalid("amount")
	client.PostJSON(route, map[string]string{"wallet_id": "invalid", "amount": "0.00"}).AssertStatus(422).AssertInvalid("wallet_id", "amount")
	client.PostJSON(route, map[string]string{"wallet_id": wallet, "amount": "1.005"}).AssertStatus(422).AssertInvalid("amount")
	client.PostJSON(route, map[string]string{"wallet_id": wallet, "amount": "100000"}).AssertStatus(202)
	client.PostJSON(route, map[string]string{"wallet_id": wallet, "amount": "1"}).AssertStatus(409)
	ctx := app.Context()
	worker, err := queue.From(ctx).Worker("database")
	if err != nil {
		t.Fatal(err)
	}
	job, err := worker.Reserve(ctx, []string{"default"})
	if err != nil || job == nil {
		t.Fatalf("reserve: %v, %v", job, err)
	}
	result, err := worker.Process(ctx, job)
	if err != nil || result.Outcome != queue.Succeeded || result.Name != "main.processPayment" {
		t.Fatalf("process: %+v, %v", result, err)
	}
	client.Get(route+"/"+id).AssertStatus(200).AssertJSONPath("decline_code", "INSUFFICIENT_BALANCE")
	if calls.Load() != 1 {
		t.Fatalf("issuer received %d calls", calls.Load())
	}
}
