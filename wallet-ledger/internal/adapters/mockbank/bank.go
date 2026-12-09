package mockbank

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
	domain "github.com/drdofx/payment-lab/wallet-ledger/internal/domain/wallet"
	"github.com/google/uuid"
)

type payoutRecord struct {
	settlement.Receipt
	Async bool `json:"async,omitempty"`
}

type input struct {
	Merchant string `json:"merchant"`
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

func Send(ctx context.Context, batch settlement.Batch) (settlement.Receipt, error) {
	body, err := json.Marshal(input{settlement.Merchant, batch.Amount, batch.Currency})
	if err != nil {
		return settlement.Receipt{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, batch.BankURL+"/payouts", bytes.NewReader(body))
	if err != nil {
		return settlement.Receipt{}, err
	}
	req.Header.Set("Idempotency-Key", batch.ID)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return settlement.Receipt{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusAccepted {
		return settlement.Receipt{}, settlement.ErrAccepted
	}
	if res.StatusCode != http.StatusOK {
		return settlement.Receipt{}, fmt.Errorf("mock bank returned HTTP %d", res.StatusCode)
	}
	const maxBody = 4096
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return settlement.Receipt{}, err
	}
	if len(raw) > maxBody {
		return settlement.Receipt{}, errors.New("mock bank receipt is too large")
	}
	var receipt settlement.Receipt
	err = json.Unmarshal(raw, &receipt)
	return receipt, err
}

func NewHandler(directory string, reject, dropResponse bool) (http.Handler, error) {
	return newHandler(directory, reject, dropResponse, false)
}

func NewAsyncHandler(directory string, reject, dropResponse bool) (http.Handler, error) {
	return newHandler(directory, reject, dropResponse, true)
}

func newHandler(directory string, reject, dropResponse, async bool) (http.Handler, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /payouts", func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("Idempotency-Key")
		var req input
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if !settlement.ValidID(id) || decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid payout request", http.StatusBadRequest)
			return
		}
		amount, amountErr := domain.MoneyFromStored(req.Amount)
		currency, currencyErr := domain.ParseCurrency(req.Currency)
		if req.Merchant != settlement.Merchant || amountErr != nil || amount.Cmp(domain.ZeroMoney()) <= 0 ||
			amount.String() != req.Amount || currencyErr != nil || currency.String() != req.Currency {
			http.Error(w, "invalid payout details", http.StatusBadRequest)
			return
		}
		status := settlement.Settled
		if reject {
			status = settlement.Rejected
		}
		desired := settlement.Receipt{BatchID: id, Reference: uuid.NewString(), Status: status, Amount: req.Amount, Currency: req.Currency, Merchant: req.Merchant}
		stored, created, err := record(directory, payoutRecord{Receipt: desired, Async: async})
		if err != nil {
			http.Error(w, "cannot store payout", http.StatusInternalServerError)
			return
		}
		receipt := stored.Receipt
		if receipt.Amount != req.Amount || receipt.Currency != req.Currency || receipt.Merchant != req.Merchant {
			http.Error(w, "payout key was used with different input", http.StatusConflict)
			return
		}
		if created && dropResponse && receipt.Status == settlement.Settled {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				conn.Close()
				return
			}
		}
		if stored.Async {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receipt)
	})
	return mux, nil
}

// shortcut: one file per payout on a local filesystem, use a transactional store for shared or high-volume deployments.
func record(directory string, desired payoutRecord) (payoutRecord, bool, error) {
	path := filepath.Join(directory, desired.BatchID+".json")
	raw, err := os.ReadFile(path)
	created := false
	if errors.Is(err, fs.ErrNotExist) {
		created, err = writeOnce(directory, path, desired)
		if err != nil {
			return payoutRecord{}, false, err
		}
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return payoutRecord{}, false, err
	}
	// Sync the directory before acknowledging a newly linked receipt, including a concurrent writer's receipt.
	dir, err := os.Open(directory)
	if err != nil {
		return payoutRecord{}, false, err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return payoutRecord{}, false, err
	}
	var stored payoutRecord
	err = json.Unmarshal(raw, &stored)
	return stored, created, err
}

func writeOnce(directory, path string, receipt payoutRecord) (bool, error) {
	tmp, err := os.CreateTemp(directory, ".payout-")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if err := json.NewEncoder(tmp).Encode(receipt); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	// Link publishes a complete receipt without replacing a concurrent winner.
	err = os.Link(tmp.Name(), path)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	return err == nil, err
}
