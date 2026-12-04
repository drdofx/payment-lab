# Implementation plan

- [x] Prove recovery with a file-backed database and a fake HTTP issuer that commits then drops the response.
- [x] Implement the SQLite engine and wallet-ledger adapter. Verify recovery, conflicting inputs, malformed responses, and issuer binding.
- [x] Boot the service with Laravel Go, register payment routes and the payment job, and use the framework's migration and worker commands.
- [x] Verify the Laravel HTTP routes and rerun the lost-response demo with the real wallet-ledger API and MySQL.
- [x] Align the Laravel app layout with the framework conventions and verify existing SQLite data and queued jobs survive the update.
- [x] Switch the payment service and database queue to PostgreSQL. Verify the recovery demo and document manual testing.
- [ ] Align Payment Lab's schema, model reads, and form validation with Laravel Go before starting reconciliation. See the framework follow-up below.
- [ ] Reconciliation milestone: define a partner CSV fixture with match, missing-side and amount mismatch cases. Match using the issuer operation ID and compare canonical amount and currency. Add a repeatable report.
- [ ] Schedule a recovery pass for stranded payments.
- [ ] In wallet-ledger, design balanced journals for top-up, transfer, payment and payout, including treatment of existing balances.

## Payment Lab framework follow-up

Apply these changes to the existing Laravel Go payment service before adding recon:

- Use Laravel's [Schema Builder](https://laravel.com/go/docs/schema) for payment schema definitions where it can express the same constraints and defaults. Preserve the migration path for existing PostgreSQL databases. Use a new migration for any schema change.
- Add a [Laravel Go payment model](https://laravel.com/go/docs/models) under `payment-lab/models/` and use it for payment reads. Preserve the insert's conflict target and the status update's `pending` condition. Keep the explicit SQL for those writes unless the builder expresses the same atomic behavior.
- Extend the [typed Laravel form validation](https://laravel.com/go/docs/validation) to report invalid wallet IDs and amounts at the HTTP boundary. Share UUID and exact-decimal rules with the engine so callers outside HTTP get the same checks. Keep the response field names and status codes.
- Verify fresh installs and upgrades with existing payment rows and pending jobs. Run the feature tests and lost-response demo on PostgreSQL. A retried request must still produce one issuer debit, and a reused ID with a different amount must still return HTTP `409`.
