package settlement

import (
	"strings"
	"testing"
)

func TestReconciliationEligibility(t *testing.T) {
	row := `{"operation_id":"a","status":"matched","lab":{"amount":"100.00","currency":"IDR"},"partner":{"amount":"100.00","currency":"IDR"}}`
	report, err := ReadReconciliation(strings.NewReader("[" + row + "]"))
	if err != nil {
		t.Fatal(err)
	}
	if err := report.RequireMatch("a", "100.00", "IDR"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ id, amount, currency string }{
		{"b", "100.00", "IDR"}, {"a", "99.00", "IDR"}, {"a", "100.00", "USD"},
	} {
		if err := report.RequireMatch(test.id, test.amount, test.currency); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	for _, change := range []string{
		strings.Replace(row, `"matched"`, `"mismatch"`, 1),
		strings.Replace(row, `"100.00"`, `"99.00"`, 1),
	} {
		report, err := ReadReconciliation(strings.NewReader("[" + change + "]"))
		if err != nil {
			t.Fatal(err)
		}
		if err := report.RequireMatch("a", "100.00", "IDR"); err == nil {
			t.Fatalf("accepted %s", change)
		}
	}
	if _, err := ReadReconciliation(strings.NewReader("[" + row + "," + row + "]")); err == nil {
		t.Fatal("accepted duplicate operation ID")
	}
}
