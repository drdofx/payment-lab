package wallet

import "time"

const (
	FundingClearing = "funding_clearing"
	MerchantPayable = "merchant_payable"
)

func WalletAccount(walletID string) string {
	return "wallet:" + walletID
}

// Journal records both sides of a posted wallet operation.
type Journal struct {
	OperationID   string
	Currency      Currency
	DebitAccount  string
	CreditAccount string
	Amount        Money
	CreatedAt     time.Time
}
