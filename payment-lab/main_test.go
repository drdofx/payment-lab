package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"github.com/drdofx/payment-lab/payment-lab/internal/payment"
)

func TestLaravelPaymentRoutesAndWorker(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(422)
		w.Write([]byte(`{"error":{"code":"INSUFFICIENT_BALANCE"}}`))
	}))
	defer issuer.Close()
	path := filepath.Join(t.TempDir(), "payments.db")
	engine, err := payment.Open(ctx, path, issuer.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	options := application(path, engine)
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	ctx = app.Context(ctx)
	migrator := db.Migrator{DB: db.From(ctx), Migrations: options.Migrations}
	if _, err := migrator.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const id = "648289d2-cc89-42de-b534-876e549d0440"
	request := func(method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id)
		res := httptest.NewRecorder()
		app.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: %d, %s", method, path, res.Code, res.Body)
		}
		return res.Body.String()
	}
	route := "/api/payments"
	request("POST", route, `{"wallet_id":"c3c15799-3cd2-46b5-aa6c-e88313d01c7e","amount":"1.005"}`, 422)
	request("POST", route, `{"wallet_id":"c3c15799-3cd2-46b5-aa6c-e88313d01c7e","amount":"100000"}`, 202)
	request("POST", route, `{"wallet_id":"c3c15799-3cd2-46b5-aa6c-e88313d01c7e","amount":"1"}`, 409)
	worker, err := queue.From(ctx).Worker("database")
	if err != nil {
		t.Fatal(err)
	}
	job, err := worker.Reserve(ctx, []string{"default"})
	if err != nil || job == nil {
		t.Fatalf("reserve: %v, %v", job, err)
	}
	result, err := worker.Process(ctx, job)
	if err != nil || result.Outcome != queue.Succeeded {
		t.Fatalf("process: %+v, %v", result, err)
	}
	body := request("GET", route+"/"+id, "", 200)
	if calls.Load() != 1 || !strings.Contains(body, `"decline_code":"INSUFFICIENT_BALANCE"`) {
		t.Fatalf("calls=%d body=%s", calls.Load(), body)
	}
}
