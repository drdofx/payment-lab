package reconciliation

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/drdofx/payment-lab/payment-lab/models"
	"github.com/drdofx/payment-lab/payment-lab/payment"
	"go.laravel.com/model"
)

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

type Entry struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type Finding struct {
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	Lab         *Entry `json:"lab,omitempty"`
	Partner     *Entry `json:"partner,omitempty"`
}

func Compare(ctx context.Context, snapshot io.Reader, currency string) ([]Finding, error) {
	if !currencyCode.MatchString(currency) {
		return nil, errors.New("local currency must be a three-letter uppercase code")
	}
	// shortcut: hold full lab snapshots in memory, switch to paginated reads and a bounded matching strategy when daily batches grow.
	findings, err := readPartner(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	payments, err := model.Query[models.Payment]().WhereEq("status", "succeeded").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range payments {
		if p.OperationID == "" {
			return nil, fmt.Errorf("successful payment %s has no operation ID", p.ID)
		}
		finding := findings[p.OperationID]
		if finding.Lab != nil {
			return nil, fmt.Errorf("duplicate operation ID %q in Payment Lab", p.OperationID)
		}
		amount, err := payment.NormalizeAmount(p.Amount)
		if err != nil {
			return nil, fmt.Errorf("payment %s: %w", p.ID, err)
		}
		finding.OperationID = p.OperationID
		finding.Lab = &Entry{Amount: amount, Currency: currency}
		switch {
		case finding.Partner == nil:
			finding.Status = "missing_partner"
		case *finding.Lab == *finding.Partner:
			finding.Status = "matched"
		default:
			finding.Status = "mismatch"
		}
		findings[p.OperationID] = finding
	}
	report := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		report = append(report, finding)
	}
	slices.SortFunc(report, func(a, b Finding) int { return strings.Compare(a.OperationID, b.OperationID) })
	return report, nil
}

func readPartner(ctx context.Context, snapshot io.Reader) (map[string]Finding, error) {
	reader := csv.NewReader(snapshot)
	reader.FieldsPerRecord = 3
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read partner CSV header: %w", err)
	}
	if !slices.Equal(header, []string{"operation_id", "amount", "currency"}) {
		return nil, errors.New("partner CSV header must be operation_id,amount,currency")
	}
	findings := make(map[string]Finding)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := reader.Read()
		if err == io.EOF {
			return findings, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read partner CSV: %w", err)
		}
		id, currency := row[0], row[2]
		line, _ := reader.FieldPos(0)
		if id == "" || !utf8.ValidString(id) || id != strings.TrimSpace(id) {
			return nil, fmt.Errorf("partner CSV line %d: invalid operation ID", line)
		}
		if _, exists := findings[id]; exists {
			return nil, fmt.Errorf("partner CSV line %d: duplicate operation ID %q", line, id)
		}
		amount, err := payment.NormalizeAmount(row[1])
		if err != nil {
			return nil, fmt.Errorf("partner CSV line %d: %w", line, err)
		}
		if !currencyCode.MatchString(currency) {
			return nil, fmt.Errorf("partner CSV line %d: currency must be a three-letter uppercase code", line)
		}
		findings[id] = Finding{OperationID: id, Status: "missing_lab", Partner: &Entry{Amount: amount, Currency: currency}}
	}
}
