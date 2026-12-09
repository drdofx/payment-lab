package mockbank

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
)

func RunDelivery(ctx context.Context, directory, callbackURL, secret string) {
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	delay := time.Second
	for ctx.Err() == nil {
		err := deliverPending(ctx, client, directory, callbackURL, secret)
		if err == nil {
			delay = time.Second
		} else if ctx.Err() == nil {
			log.Printf("payout callback will retry in %s: %v", delay, err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if err != nil {
				delay = min(2*delay, 30*time.Second)
			}
		}
	}
}

// shortcut: scan the local payout directory for this lab, use an indexed outbox for larger volumes.
func deliverPending(ctx context.Context, client *http.Client, directory, callbackURL, secret string) error {
	files, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	dir, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	// Make the discovered delivery records durable before sending any callbacks.
	if err := dir.Sync(); err != nil {
		return err
	}
	var failed error
	for _, file := range files {
		name := file.Name()
		id, receiptFile := strings.CutSuffix(name, ".json")
		if !receiptFile || !settlement.ValidID(id) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		ack := filepath.Join(directory, id+".acked")
		if _, err := os.Stat(ack); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			failed = err
			continue
		}
		raw, err := os.ReadFile(filepath.Join(directory, name))
		var record payoutRecord
		if err == nil {
			err = json.Unmarshal(raw, &record)
		}
		if err == nil {
			if !record.Async {
				continue
			}
			raw, err = json.Marshal(record.Receipt)
		}
		if err == nil {
			err = deliver(ctx, client, callbackURL, secret, raw)
		}
		if err != nil {
			failed = fmt.Errorf("batch %s: %w", id, err)
			continue
		}
		// A lost acknowledgement marker only causes a safe replay.
		if err := os.WriteFile(ack, nil, 0600); err != nil {
			failed = err
		}
	}
	return failed
}

func deliver(ctx context.Context, client *http.Client, callbackURL, secret string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, callbackURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(settlement.SignatureHeader, settlement.Sign(secret, body))
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("callback returned HTTP %d", res.StatusCode)
	}
	return nil
}
