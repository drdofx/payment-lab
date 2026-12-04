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

	_ "modernc.org/sqlite"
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

type Engine struct {
	db     *sql.DB
	issuer *url.URL
	client *http.Client
}

func Open(ctx context.Context, path, issuer string) (*Engine, error) {
	base, err := url.Parse(issuer)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, fmt.Errorf("issuer must be an HTTP(S) base URL")
	}
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") || strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("payment database must be an ordinary filesystem path")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA busy_timeout = 5000"); err == nil {
		_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS payments (
   id TEXT PRIMARY KEY,
   wallet_id TEXT NOT NULL,
   amount TEXT NOT NULL,
   status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','succeeded','declined')),
   operation_id TEXT NOT NULL DEFAULT '',
   decline_code TEXT NOT NULL DEFAULT ''
  );
  CREATE TABLE IF NOT EXISTS issuer_binding (
   id INTEGER PRIMARY KEY CHECK (id = 1),
   url TEXT NOT NULL
  )`)
	}
	issuerURL := strings.TrimRight(base.String(), "/")
	if err == nil {
		_, err = db.ExecContext(ctx, `INSERT INTO issuer_binding(id,url) VALUES(1,?) ON CONFLICT(id) DO NOTHING`, issuerURL)
	}
	if err == nil {
		var bound string
		err = db.QueryRowContext(ctx, `SELECT url FROM issuer_binding WHERE id=1`).Scan(&bound)
		if err == nil && bound != issuerURL {
			err = fmt.Errorf("payment database is already bound to a different issuer URL")
		}
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Engine{db: db, issuer: base, client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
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
	_, err := e.db.ExecContext(ctx, `INSERT INTO payments(id,wallet_id,amount) VALUES(?,?,?) ON CONFLICT(id) DO NOTHING`, id, wallet, amount)
	if err != nil {
		return Payment{}, err
	}
	p, err := e.Get(ctx, id)
	if err == nil && (p.WalletID != wallet || p.Amount != amount) {
		return Payment{}, ErrConflict
	}
	return p, err
}

func (e *Engine) Get(ctx context.Context, id string) (Payment, error) {
	var p Payment
	err := e.db.QueryRowContext(ctx, `SELECT id,wallet_id,amount,status,operation_id,decline_code FROM payments WHERE id=?`, id).Scan(&p.ID, &p.WalletID, &p.Amount, &p.Status, &p.OperationID, &p.DeclineCode)
	return p, err
}

func (e *Engine) Process(ctx context.Context, id string) (Payment, error) {
	p, err := e.Get(ctx, id)
	if err != nil || p.Status != "pending" {
		return p, err
	}
	status, operation, decline, err := e.debit(ctx, p)
	if err != nil {
		return p, err
	}
	_, err = e.db.ExecContext(ctx, `UPDATE payments SET status=?,operation_id=?,decline_code=? WHERE id=? AND status='pending'`, status, operation, decline, id)
	if err != nil {
		return p, err
	}
	return e.Get(ctx, id)
}

func (e *Engine) Close() error {
	return e.db.Close()
}
