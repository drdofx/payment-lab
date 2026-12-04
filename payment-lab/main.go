package main

import (
	"github.com/drdofx/payment-lab/payment-lab/bootstrap"
	"go.laravel.com"
)

func main() {
	laravel.Run(bootstrap.Options())
}
