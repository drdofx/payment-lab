package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/drdofx/payment-lab/payment-lab/models"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var ErrInvalidInput = errors.New("invalid payment input")
var ErrConflict = errors.New("payment ID was already used for different input")

type Engine struct {
	db     *db.DB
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

func New(database *db.DB, issuer *url.URL) *Engine {
	return &Engine{db: database, issuer: issuer, client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (e *Engine) checkIssuer(ctx context.Context) error {
	issuerURL := strings.TrimRight(e.issuer.String(), "/")
	binding := db.Table("issuer_binding").On(e.db)
	bound, err := binding.WhereEq("id", 1).Value[string](ctx, "url")
	if db.IsNotFound(err) {
		if _, err := binding.Upsert(ctx, []db.Values{{"id": 1, "url": issuerURL}}, []string{"id"}, []string{}); err != nil {
			return err
		}
		bound, err = binding.WhereEq("id", 1).Value[string](ctx, "url")
	}
	if err != nil {
		return err
	}
	if bound != issuerURL {
		return errors.New("payment database is already bound to a different issuer URL")
	}
	return nil
}

func (e *Engine) Submit(ctx context.Context, id, wallet, amount string) (models.Payment, error) {
	if !ValidID(id) || !ValidID(wallet) {
		return models.Payment{}, fmt.Errorf("%w: payment and wallet IDs must be lowercase UUIDs", ErrInvalidInput)
	}
	amount, err := NormalizeAmount(amount)
	if err != nil {
		return models.Payment{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	if err := e.checkIssuer(ctx); err != nil {
		return models.Payment{}, err
	}
	_, err = db.Table("payments").On(e.db).Upsert(ctx,
		[]db.Values{{"id": id, "wallet_id": wallet, "amount": amount}}, []string{"id"}, []string{})
	if err != nil {
		return models.Payment{}, err
	}
	p, err := e.get(ctx, id)
	if err == nil && (p.WalletID != wallet || p.Amount != amount) {
		return models.Payment{}, ErrConflict
	}
	return p, err
}

func (e *Engine) Get(ctx context.Context, id string) (models.Payment, error) {
	if err := e.checkIssuer(ctx); err != nil {
		return models.Payment{}, err
	}
	return e.get(ctx, id)
}

func (e *Engine) get(ctx context.Context, id string) (models.Payment, error) {
	return model.Query[models.Payment]().On(e.db).Find(ctx, id)
}

func (e *Engine) Process(ctx context.Context, id string) (models.Payment, error) {
	if err := e.checkIssuer(ctx); err != nil {
		return models.Payment{}, err
	}
	p, err := e.get(ctx, id)
	if err != nil || p.Status != "pending" {
		return p, err
	}
	status, operation, decline, err := e.debit(ctx, p)
	if err != nil {
		return p, err
	}
	_, err = model.Query[models.Payment]().On(e.db).WhereEq("id", id).WhereEq("status", "pending").
		Update(ctx, db.Values{"status": status, "operation_id": operation, "decline_code": decline})
	if err != nil {
		return p, err
	}
	return e.get(ctx, id)
}
