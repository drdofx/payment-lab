package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
	"github.com/gofiber/fiber/v3"
)

func RegisterPayoutWebhook(app *fiber.App, store settlement.PayoutStore, secret string) {
	if secret == "" {
		return
	}
	app.Post("/webhooks/payouts", func(c fiber.Ctx) error {
		body := c.BodyRaw()
		if len(body) > 4096 {
			return c.SendStatus(fiber.StatusRequestEntityTooLarge)
		}
		if !settlement.VerifySignature(secret, body, c.Get(settlement.SignatureHeader)) {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		var receipt settlement.Receipt
		if err := json.Unmarshal(body, &receipt); err != nil || !settlement.ValidID(receipt.BatchID) {
			return c.SendStatus(fiber.StatusBadRequest)
		}
		_, err := store.Finalize(c.Context(), receipt.BatchID, receipt)
		switch {
		case err == nil:
			return c.SendStatus(fiber.StatusNoContent)
		case errors.Is(err, sql.ErrNoRows):
			return c.SendStatus(fiber.StatusNotFound)
		case errors.Is(err, settlement.ErrConflictingReceipt):
			return c.SendStatus(fiber.StatusConflict)
		default:
			return c.SendStatus(fiber.StatusInternalServerError)
		}
	})
}
