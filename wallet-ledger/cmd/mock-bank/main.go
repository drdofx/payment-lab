package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mockbank"
	"github.com/drdofx/payment-lab/wallet-ledger/internal/application/settlement"
)

func main() {
	address := flag.String("addr", "127.0.0.1:8083", "listen address")
	directory := flag.String("data", "mock-bank-data", "persistent mock payout receipt directory")
	drop := flag.Bool("drop-first-response", false, "drop the response after each new successful payout commits")
	reject := flag.Bool("reject", false, "reject new payouts")
	callback := flag.String("callback-url", "", "enable asynchronous payouts and deliver receipts to this URL")
	flag.Parse()
	newHandler := mockbank.NewHandler
	var callbackURL, secret string
	if *callback != "" {
		var err error
		callbackURL, err = settlement.ParseBankURL(*callback)
		secret = os.Getenv("PAYOUT_WEBHOOK_SECRET")
		if err != nil || secret == "" {
			log.Fatal("async payouts require an HTTP(S) callback URL and PAYOUT_WEBHOOK_SECRET")
		}
		newHandler = mockbank.NewAsyncHandler
	}
	handler, err := newHandler(*directory, *reject, *drop)
	if err != nil {
		log.Fatal(err)
	}
	if callbackURL != "" {
		go mockbank.RunDelivery(context.Background(), *directory, callbackURL, secret)
	}
	server := http.Server{Addr: *address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	log.Printf("mock bank listening on %s", *address)
	log.Fatal(server.ListenAndServe())
}
