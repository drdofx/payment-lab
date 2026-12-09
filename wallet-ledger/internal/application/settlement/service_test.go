package settlement

import (
	"context"
	"errors"
	"testing"
)

func TestPayoutOnlyFinalizesMatchingReceipt(t *testing.T) {
	batch := Batch{ID: "id", BankURL: "http://mock", Status: Pending, Amount: "250000.00", Currency: "IDR"}
	store := &testStore{batch: batch}
	for _, test := range []struct {
		received Receipt
		err      error
	}{
		{err: errors.New("lost response")},
		{received: Receipt{BatchID: "id", Reference: "receipt", Status: Settled, Amount: "1.00", Currency: "IDR", Merchant: Merchant}},
	} {
		_, err := Payout(t.Context(), store, "id", func(context.Context, Batch) (Receipt, error) { return test.received, test.err })
		if err == nil || store.finalized {
			t.Fatal("unconfirmed payout was finalized")
		}
	}
	receipt := Receipt{BatchID: "id", Reference: "receipt", Status: Settled, Amount: batch.Amount, Currency: batch.Currency, Merchant: Merchant}
	if _, err := Payout(t.Context(), store, "id", func(context.Context, Batch) (Receipt, error) { return receipt, nil }); err != nil || !store.finalized {
		t.Fatalf("confirmed payout not finalized: %v", err)
	}
}

type testStore struct {
	batch     Batch
	finalized bool
}

func (s *testStore) Get(context.Context, string) (Batch, error) { return s.batch, nil }
func (s *testStore) Finalize(_ context.Context, _ string, r Receipt) (Batch, error) {
	s.finalized = true
	s.batch.Status = r.Status
	return s.batch, nil
}

func TestAcceptedPayoutStaysPending(t *testing.T) {
	store := &testStore{batch: Batch{Status: Pending}}
	batch, err := Payout(t.Context(), store, "id", func(context.Context, Batch) (Receipt, error) {
		return Receipt{}, ErrAccepted
	})
	if err != nil || batch.Status != Pending || store.finalized {
		t.Fatalf("accepted payout: %+v, %v", batch, err)
	}
}
