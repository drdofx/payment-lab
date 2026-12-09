//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/http"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mockbank"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mysql"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
	application "github.com/drdofx/payment-lab/wallet-ledger/internal/application/wallet"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

func TestPayoutWebhookRedelivery(t *testing.T) {
	for _, outcome := range []string{settlement.Settled, settlement.Rejected} {
		t.Run(outcome, func(t *testing.T) {
			db, services := setup(t)
			repo := mysql.NewSettlementRepository(db)
			wallet := createWallet(t, services, "webhook", "create-webhook")
			mutateAmount(t, services.TopUp, wallet, "100000", "fund-webhook", application.OperationTopUp)
			payment := settlementPayment(t, services, wallet, "100000", "pay-webhook")
			dir := t.TempDir()
			handler, err := mockbank.NewAsyncHandler(dir, outcome == settlement.Rejected, true)
			if err != nil {
				t.Fatal(err)
			}
			bank := httptest.NewServer(handler)
			defer bank.Close()
			id := uuid.NewString()
			if _, err := repo.Create(t.Context(), id, bank.URL, []string{payment}); err != nil {
				t.Fatal(err)
			}
			attemptsBeforeCallback := 2
			if outcome == settlement.Settled {
				if _, err := settlement.Payout(t.Context(), repo, id, mockbank.Send); err == nil {
					t.Fatal("expected lost payout acceptance response")
				}
				// Resume the callback from disk without resubmitting the payout.
				attemptsBeforeCallback = 0
			}
			for range attemptsBeforeCallback {
				batch, err := settlement.Payout(t.Context(), repo, id, mockbank.Send)
				if err != nil || batch.Status != settlement.Pending {
					t.Fatalf("accepted payout: %+v, %v", batch, err)
				}
			}
			assertSettlementState(t, repo, id, settlement.Pending, db, 0)
			raw, err := os.ReadFile(filepath.Join(dir, id+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var receipt settlement.Receipt
			if err := json.Unmarshal(raw, &receipt); err != nil {
				t.Fatal(err)
			}

			const secret = "test-webhook-secret"
			app := fiber.New()
			httpapi.RegisterPayoutWebhook(app, repo, secret)
			post := func(body []byte, signingKey string, expected int) {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, "/webhooks/payouts", bytes.NewReader(body))
				req.Header.Set(settlement.SignatureHeader, settlement.Sign(signingKey, body))
				res, err := app.Test(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				if res.StatusCode != expected {
					t.Fatalf("callback status = %d, want %d", res.StatusCode, expected)
				}
			}
			post(raw, "wrong-secret", http.StatusUnauthorized)
			changed := receipt
			changed.Amount = "1.00"
			body, _ := json.Marshal(changed)
			post(body, secret, http.StatusConflict)
			changed = receipt
			changed.BatchID = uuid.NewString()
			body, _ = json.Marshal(changed)
			post(body, secret, http.StatusNotFound)
			assertSettlementState(t, repo, id, settlement.Pending, db, 0)

			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var attempts atomic.Int32
			callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				res, err := app.Test(r)
				if err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				defer res.Body.Close()
				if attempts.Add(1) == 1 {
					if res.StatusCode != http.StatusNoContent {
						t.Errorf("first callback status = %d", res.StatusCode)
					}
					conn, _, err := http.NewResponseController(w).Hijack()
					if err != nil {
						t.Error(err)
					} else {
						conn.Close()
					}
					stop()
					return
				}
				w.WriteHeader(res.StatusCode)
			}))
			defer callback.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				mockbank.RunDelivery(ctx, dir, callback.URL+"/webhooks/payouts", secret)
			}()
			select {
			case <-done:
			case <-time.After(6 * time.Second):
				t.Fatal("callback did not run")
			}
			journals := 0
			if outcome == settlement.Settled {
				journals = 1
			}
			assertSettlementState(t, repo, id, outcome, db, journals)
			ack := filepath.Join(dir, id+".acked")
			if _, err := os.Stat(ack); !os.IsNotExist(err) {
				t.Fatalf("lost response was acknowledged: %v", err)
			}

			// Start a fresh delivery loop using only the persisted bank files.
			ctx, stopAgain := context.WithCancel(t.Context())
			defer stopAgain()
			done = make(chan struct{})
			go func() {
				defer close(done)
				mockbank.RunDelivery(ctx, dir, callback.URL+"/webhooks/payouts", secret)
			}()
			deadline := time.Now().Add(6 * time.Second)
			for {
				if _, err := os.Stat(ack); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("redelivery was not acknowledged")
				}
				time.Sleep(10 * time.Millisecond)
			}
			stopAgain()
			<-done
			if attempts.Load() != 2 {
				t.Fatalf("callback attempts = %d, want 2", attempts.Load())
			}
			batch, err := repo.Get(t.Context(), id)
			if err != nil || batch.BankReference != receipt.Reference {
				t.Fatalf("receipt changed: %+v, %v", batch, err)
			}
			changed = receipt
			changed.Reference = uuid.NewString()
			body, _ = json.Marshal(changed)
			post(body, secret, http.StatusConflict)
			assertSettlementState(t, repo, id, outcome, db, journals)
		})
	}
}
