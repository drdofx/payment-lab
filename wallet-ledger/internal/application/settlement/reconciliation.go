package settlement

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type reconciliationEntry struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type reconciliationFinding struct {
	OperationID string               `json:"operation_id"`
	Status      string               `json:"status"`
	Lab         *reconciliationEntry `json:"lab"`
	Partner     *reconciliationEntry `json:"partner"`
}

type ReconciliationReport map[string]reconciliationFinding

func ReadReconciliation(r io.Reader) (ReconciliationReport, error) {
	const maxSize = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSize {
		return nil, errors.New("reconciliation report exceeds 16 MiB")
	}
	var findings []reconciliationFinding
	if err := json.Unmarshal(raw, &findings); err != nil {
		return nil, fmt.Errorf("read reconciliation report: %w", err)
	}
	if findings == nil {
		return nil, errors.New("reconciliation report must be a JSON array")
	}
	report := make(ReconciliationReport, len(findings))
	for _, finding := range findings {
		if _, exists := report[finding.OperationID]; exists || finding.OperationID == "" {
			return nil, fmt.Errorf("invalid or duplicate reconciliation operation ID %q", finding.OperationID)
		}
		report[finding.OperationID] = finding
	}
	return report, nil
}

func (r ReconciliationReport) RequireMatch(operationID, amount, currency string) error {
	finding, exists := r[operationID]
	if !exists {
		return fmt.Errorf("payment %s held: absent from reconciliation report", operationID)
	}
	if finding.Status != "matched" {
		return fmt.Errorf("payment %s held: reconciliation status %q", operationID, finding.Status)
	}
	expected := reconciliationEntry{Amount: amount, Currency: currency}
	if finding.Lab == nil || finding.Partner == nil || *finding.Lab != expected || *finding.Partner != expected {
		return fmt.Errorf("payment %s held: reconciliation amount or currency differs from issuer journal", operationID)
	}
	return nil
}
