package payment

import (
	"errors"
	"regexp"
	"strings"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,2})?$`)

func ValidID(id string) bool {
	return uuidPattern.MatchString(id)
}

func NormalizeAmount(amount string) (string, error) {
	if !amountPattern.MatchString(amount) {
		return "", errors.New("amount must have up to 18 integer digits and two decimal digits")
	}
	whole, fraction, _ := strings.Cut(amount, ".")
	canonical := whole + "." + (fraction + "00")[:2]
	if canonical == "0.00" {
		return "", errors.New("amount must be positive")
	}
	return canonical, nil
}
