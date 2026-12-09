package settlement

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

const (
	Merchant = "lab-merchant"
	Pending  = "pending"
	Settled  = "settled"
	Rejected = "rejected"
)

var (
	ErrAccepted           = errors.New("bank accepted payout for asynchronous processing")
	ErrConflictingReceipt = errors.New("bank receipt conflicts with settlement batch")
)

type Batch struct {
	ID            string `json:"id"`
	BankURL       string `json:"bank_url"`
	Status        string `json:"status"`
	Amount        string `json:"amount"`
	Currency      string `json:"currency"`
	BankReference string `json:"bank_reference,omitempty"`
}

type Receipt struct {
	BatchID   string `json:"batch_id"`
	Reference string `json:"reference"`
	Status    string `json:"status"`
	Amount    string `json:"amount"`
	Currency  string `json:"currency"`
	Merchant  string `json:"merchant"`
}

type PayoutStore interface {
	Get(context.Context, string) (Batch, error)
	Finalize(context.Context, string, Receipt) (Batch, error)
}

func ValidID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func ParseBankURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("bank URL must be an HTTP(S) base URL")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func Payout(ctx context.Context, store PayoutStore, id string, send func(context.Context, Batch) (Receipt, error)) (Batch, error) {
	batch, err := store.Get(ctx, id)
	if err != nil || batch.Status != Pending {
		return batch, err
	}
	receipt, err := send(ctx, batch)
	if errors.Is(err, ErrAccepted) {
		return batch, nil
	}
	if err != nil {
		return batch, fmt.Errorf("payout outcome unknown: %w", err)
	}
	if !Matches(batch, receipt) {
		return batch, errors.New("payout outcome unknown: bank receipt does not match the batch")
	}
	return store.Finalize(ctx, id, receipt)
}

func Matches(batch Batch, receipt Receipt) bool {
	return receipt.BatchID == batch.ID && receipt.Reference != "" &&
		(receipt.Status == Settled || receipt.Status == Rejected) &&
		receipt.Amount == batch.Amount && receipt.Currency == batch.Currency && receipt.Merchant == Merchant
}
