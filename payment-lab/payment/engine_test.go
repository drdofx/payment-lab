package payment

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/drdofx/payment-lab/payment-lab/database/migrations"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
)

const paymentID = "648289d2-cc89-42de-b534-876e549d0440"
const walletID = "c3c15799-3cd2-46b5-aa6c-e88313d01c7e"

func TestLostIssuerResponse(t *testing.T) {
	var debits atomic.Int32
	var requests atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/wallets/"+walletID+"/pay" || r.Header.Get("Idempotency-Key") != paymentID {
			t.Error("issuer received incorrect payment request")
			w.WriteHeader(400)
			return
		}
		if requests.Add(1) == 1 {
			debits.Add(1)
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
			return
		}
		fmt.Fprint(w, `{"data":{"operation_id":"issuer-operation"}}`)
	}))
	defer issuer.Close()
	path := filepath.Join(t.TempDir(), "payments.db")
	ctx := context.Background()
	engine, conn := openTestEngine(t, path, issuer.URL)
	p, err := engine.Submit(ctx, paymentID, walletID, "100000")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Process(ctx, p.ID); err == nil {
		t.Fatal("expected lost response")
	}
	conn.Close()

	engine, conn = openTestEngine(t, path, issuer.URL)
	defer conn.Close()
	p, err = engine.Get(ctx, paymentID)
	if err != nil || p.Status != "pending" {
		t.Fatalf("before replay: %+v, %v", p, err)
	}
	if _, err := engine.Submit(ctx, paymentID, walletID, "1"); err == nil {
		t.Fatal("accepted different amount for existing ID")
	}
	p, err = engine.Process(ctx, paymentID)
	if err != nil || p.Status != "succeeded" || p.OperationID != "issuer-operation" {
		t.Fatalf("after replay: %+v, %v", p, err)
	}
	if _, err := engine.Process(ctx, paymentID); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 || debits.Load() != 1 {
		t.Fatalf("requests=%d debits=%d", requests.Load(), debits.Load())
	}
}

func TestIssuerBindingAndMalformedResponse(t *testing.T) {
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"data":{"operation_id":"issuer-operation"}} garbage`)
	}))
	defer issuer.Close()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "payments.db")
	engine, conn := openTestEngine(t, path, issuer.URL)
	defer conn.Close()
	if _, err := engine.Submit(ctx, paymentID, walletID, "1"); err != nil {
		t.Fatal(err)
	}
	other, otherConn := openTestEngine(t, path, issuer.URL+"/different-issuer")
	defer otherConn.Close()
	if _, err := other.Process(ctx, paymentID); err == nil {
		t.Error("processed payment against a different issuer")
	}
	if calls.Load() != 0 {
		t.Fatal("the wrong issuer received a debit request")
	}
	if p, err := engine.Process(ctx, paymentID); err == nil || p.Status != "pending" {
		t.Fatalf("malformed response: %+v, %v", p, err)
	}
}

func openTestEngine(t *testing.T, path, issuerURL string) (*Engine, *db.DB) {
	t.Helper()
	issuer, err := ParseIssuerURL(issuerURL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	migrator := db.Migrator{DB: conn, Migrations: migrations.All}
	if _, err := migrator.Migrate(t.Context()); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	return New(conn, issuer), conn
}
