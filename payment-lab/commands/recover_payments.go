package commands

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/drdofx/payment-lab/payment-lab/jobs"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

const recoveryBatchSize = 100
const recoveryCooldown = 5 * time.Minute

type RecoverPayments struct{}

func (RecoverPayments) Name() string        { return "payments:recover" }
func (RecoverPayments) Description() string { return "Requeue stale pending payments" }

func (RecoverPayments) Run(ctx context.Context, c *console.Console) error {
	now := date.Now(ctx).UTC()
	due := db.Table("payments").WhereEq("status", "pending").Where("recover_after", "<=", now)
	ids, err := due.OrderBy("recover_after").OrderBy("id").Limit(recoveryBatchSize).Pluck[string](ctx, "id")
	if err != nil {
		return err
	}

	queued := 0
	var failures []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		claimed, err := due.WhereEq("id", id).Update(ctx, db.Values{"recover_after": now.Add(recoveryCooldown)})
		if err != nil {
			failures = append(failures, fmt.Errorf("claim recovery for %s: %w", id, err))
			continue
		}
		if claimed == 0 {
			continue
		}
		// Keep the deadline if dispatch fails so the next sweep can retry after the cooldown.
		if _, err := queue.Dispatch(ctx, jobs.ProcessPayment{ID: id}); err != nil {
			failures = append(failures, fmt.Errorf("enqueue recovery for %s: %w", id, err))
			continue
		}
		queued++
	}
	fmt.Fprintf(c.Stdout(), "Queued %d payment(s) for recovery.\n", queued)
	return errors.Join(failures...)
}
