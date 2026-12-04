# Implementation plan

- [x] Prove recovery with a file-backed database and a fake HTTP issuer that commits then drops the response.
- [x] Implement the SQLite engine and wallet-ledger adapter. Verify recovery, conflicting inputs, malformed responses, and issuer binding.
- [x] Boot the service with Laravel Go, register payment routes and the payment job, and use the framework's migration and worker commands.
- [x] Verify the Laravel HTTP routes and rerun the lost-response demo with the real wallet-ledger API and MySQL.
- [x] Align the Laravel app layout with the framework conventions and verify existing SQLite data and queued jobs survive the update.
- [x] Switch the payment service and database queue to PostgreSQL. Verify the recovery demo and document manual testing.
- [ ] Reconciliation milestone: define a partner CSV fixture with match, missing-side and amount mismatch cases. Match using the issuer operation ID and compare canonical amount and currency. Add a repeatable report.
- [ ] Schedule a recovery pass for stranded payments.
- [ ] In wallet-ledger, design balanced journals for top-up, transfer, payment and payout, including treatment of existing balances.
