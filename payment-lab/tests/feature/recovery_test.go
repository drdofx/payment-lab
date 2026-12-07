package feature_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drdofx/payment-lab/payment-lab/services"
	"github.com/drdofx/payment-lab/payment-lab/tests"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queue"
)

func TestRecoverPendingPaymentWithoutAQueuedJob(t *testing.T) {
	const id = "648289d2-cc89-42de-b534-876e549d0440"
	const wallet = "c3c15799-3cd2-46b5-aa6c-e88313d01c7e"
	const fresh = "648289d2-cc89-42de-b534-876e549d0441"
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != id {
			t.Error("recovery changed the issuer idempotency key")
		}
		calls.Add(1)
		fmt.Fprint(w, `{"data":{"operation_id":"recovered-operation"}}`)
	}))
	defer issuer.Close()
	app := tests.New(t, laraveltest.Env(map[string]string{"ISSUER_URL": issuer.URL}))
	app.Command("schedule:list").AssertSuccessful().AssertOutputContains("payments:recover")
	ctx := app.Context()
	engine := services.From(ctx).Payments
	for _, key := range []string{id, fresh} {
		if _, err := engine.Submit(ctx, key, wallet, "100000"); err != nil {
			t.Fatal(err)
		}
	}
	deadline, err := db.Table("payments").WhereEq("id", fresh).Value[time.Time](ctx, "recover_after")
	if remaining := time.Until(deadline); err != nil || remaining < 50*time.Second || remaining > 70*time.Second {
		t.Fatalf("fresh payment recovery deadline: %v, %v", deadline, err)
	}
	if _, err := db.Table("payments").WhereEq("id", id).Update(ctx, db.Values{"recover_after": time.Now().UTC().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}

	app.Command("payments:recover").AssertSuccessful().AssertOutputContains("Queued 1")
	app.Command("payments:recover").AssertSuccessful().AssertOutputContains("Queued 0")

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
	if _, err := db.Table("payments").WhereEq("id", id).Update(ctx, db.Values{"recover_after": time.Now().UTC().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	app.Command("payments:recover").AssertSuccessful().AssertOutputContains("Queued 0")
	if job, err = worker.Reserve(ctx, []string{"default"}); err != nil || job != nil {
		t.Fatalf("unexpected job: %v, %v", job, err)
	}
	p, err := engine.Get(ctx, id)
	if err != nil || p.Status != "succeeded" || p.OperationID != "recovered-operation" || calls.Load() != 1 {
		t.Fatalf("payment: %+v, issuer calls: %d, error: %v", p, calls.Load(), err)
	}
}
