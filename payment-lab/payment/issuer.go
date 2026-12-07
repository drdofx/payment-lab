package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/drdofx/payment-lab/payment-lab/models"
)

func (e *Engine) debit(ctx context.Context, p models.Payment) (status, operation, decline string, err error) {
	endpoint := e.issuer.JoinPath("api", "v1", "wallets", p.WalletID, "pay")
	// submit guarantees that the canonical amount contains only decimal digits and a dot.
	body := bytes.NewBufferString(`{"amount":"` + p.Amount + `"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), body)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", p.ID)
	resp, err := e.client.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("issuer outcome unknown: %w", err)
	}
	defer resp.Body.Close()
	var result struct {
		Data struct {
			OperationID string `json:"operation_id"`
		} `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	const maxBody = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return "", "", "", fmt.Errorf("issuer outcome unknown (HTTP %d): %w", resp.StatusCode, err)
	}
	if len(data) > maxBody {
		return "", "", "", fmt.Errorf("issuer outcome unknown: response exceeded %d bytes", maxBody)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", "", "", fmt.Errorf("issuer outcome unknown (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode == http.StatusOK && result.Data.OperationID != "" && result.Error.Code == "" {
		return "succeeded", result.Data.OperationID, "", nil
	}
	code := result.Error.Code
	if (resp.StatusCode == 404 && code == "WALLET_NOT_FOUND") ||
		(resp.StatusCode == 422 && (code == "INSUFFICIENT_BALANCE" || code == "WALLET_SUSPENDED")) {
		return "declined", "", code, nil
	}
	return "", "", "", fmt.Errorf("issuer outcome unknown (HTTP %d, code %q)", resp.StatusCode, code)
}
