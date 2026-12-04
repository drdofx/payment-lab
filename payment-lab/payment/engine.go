package payment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var ErrInvalidInput = errors.New("invalid payment input")
var ErrConflict = errors.New("payment ID was already used for different input")

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,2})?$`)

type Payment struct {
	ID          string `json:"id"`
	WalletID    string `json:"wallet_id"`
	Amount      string `json:"amount"`
	Status      string `json:"status"`
	OperationID string `json:"operation_id,omitempty"`
	DeclineCode string `json:"decline_code,omitempty"`
}

type Database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Engine struct {
	db     Database
	issuer *url.URL
	client *http.Client
}

func ParseIssuerURL(issuer string) (*url.URL, error) {
	base, err := url.Parse(issuer)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, errors.New("isn't an HTTP(S) base URL")
	}
	return base, nil
}

func New(database Database, issuer *url.URL) *Engine {
	return &Engine{db: database, issuer: issuer, client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (e *Engine) checkIssuer(ctx context.Context) error {
	issuerURL := strings.TrimRight(e.issuer.String(), "/")
	var bound string
	err := e.db.QueryRowContext(ctx, `SELECT url FROM issuer_binding WHERE id=1`).Scan(&bound)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := e.db.ExecContext(ctx, `INSERT INTO issuer_binding(id,url) VALUES(1,$1) ON CONFLICT(id) DO NOTHING`, issuerURL); err != nil {
			return err
		}
		err = e.db.QueryRowContext(ctx, `SELECT url FROM issuer_binding WHERE id=1`).Scan(&bound)
	}
	if err != nil {
		return err
	}
	if bound != issuerURL {
		return errors.New("payment database is already bound to a different issuer URL")
	}
	return nil
}

func (e *Engine) Submit(ctx context.Context, id, wallet, amount string) (Payment, error) {
	if !uuidPattern.MatchString(id) || !uuidPattern.MatchString(wallet) {
		return Payment{}, fmt.Errorf("%w: payment and wallet IDs must be lowercase UUIDs", ErrInvalidInput)
	}
	if !amountPattern.MatchString(amount) {
		return Payment{}, fmt.Errorf("%w: amount must have up to 18 integer digits and two decimal digits", ErrInvalidInput)
	}
	whole, fraction, _ := strings.Cut(amount, ".")
	amount = whole + "." + (fraction + "00")[:2]
	if amount == "0.00" {
		return Payment{}, fmt.Errorf("%w: amount must be positive", ErrInvalidInput)
	}
	if err := e.checkIssuer(ctx); err != nil {
		return Payment{}, err
	}
	_, err := e.db.ExecContext(ctx, `INSERT INTO payments(id,wallet_id,amount) VALUES($1,$2,$3) ON CONFLICT(id) DO NOTHING`, id, wallet, amount)
	if err != nil {
		return Payment{}, err
	}
	p, err := e.get(ctx, id)
	if err == nil && (p.WalletID != wallet || p.Amount != amount) {
		return Payment{}, ErrConflict
	}
	return p, err
}

func (e *Engine) Get(ctx context.Context, id string) (Payment, error) {
	if err := e.checkIssuer(ctx); err != nil {
		return Payment{}, err
	}
	return e.get(ctx, id)
}

func (e *Engine) get(ctx context.Context, id string) (Payment, error) {
	var p Payment
	err := e.db.QueryRowContext(ctx, `SELECT id,wallet_id,amount,status,operation_id,decline_code FROM payments WHERE id=$1`, id).Scan(&p.ID, &p.WalletID, &p.Amount, &p.Status, &p.OperationID, &p.DeclineCode)
	return p, err
}

func (e *Engine) Process(ctx context.Context, id string) (Payment, error) {
	if err := e.checkIssuer(ctx); err != nil {
		return Payment{}, err
	}
	p, err := e.get(ctx, id)
	if err != nil || p.Status != "pending" {
		return p, err
	}
	status, operation, decline, err := e.debit(ctx, p)
	if err != nil {
		return p, err
	}
	_, err = e.db.ExecContext(ctx, `UPDATE payments SET status=$1,operation_id=$2,decline_code=$3 WHERE id=$4 AND status='pending'`, status, operation, decline, id)
	if err != nil {
		return p, err
	}
	return e.get(ctx, id)
}
