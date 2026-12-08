package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/drdofx/payment-lab/wallet-ledger/internal/adapters/mockbank"
)

func main() {
	address := flag.String("addr", "127.0.0.1:8083", "listen address")
	directory := flag.String("data", "mock-bank-data", "persistent mock payout receipt directory")
	drop := flag.Bool("drop-first-response", false, "drop the response after each new successful payout commits")
	reject := flag.Bool("reject", false, "reject new payouts")
	flag.Parse()
	handler, err := mockbank.NewHandler(*directory, *reject, *drop)
	if err != nil {
		log.Fatal(err)
	}
	server := http.Server{Addr: *address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	log.Printf("mock bank listening on %s", *address)
	log.Fatal(server.ListenAndServe())
}
