package models

type Payment struct {
	ID          string `json:"id"`
	WalletID    string `json:"wallet_id"`
	Amount      string `json:"amount"`
	Status      string `json:"status"`
	OperationID string `json:"operation_id,omitempty"`
	DeclineCode string `json:"decline_code,omitempty"`
}
