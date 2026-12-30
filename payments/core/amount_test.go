package payments

import (
	"strings"
	"testing"
)

func TestAmountCanonical(t *testing.T) {
	for _, tt := range []struct {
		asset, input, want string
	}{
		{"XTR", "00020", "20"},
		{"USDT", "0008.490000", "8.49"},
		{"USDT", "0.000001", "0.000001"},
		{"XTR", "10.00", "10"},
		{"A", strings.Repeat("9", 78) + "." + strings.Repeat("8", 38), strings.Repeat("9", 78) + "." + strings.Repeat("8", 38)},
	} {
		got, err := NewAmount(tt.asset, tt.input)
		if err != nil || got != (Amount{Currency: tt.asset, Value: tt.want}) {
			t.Fatalf("NewAmount(%q, %q) = %+v, %v", tt.asset, tt.input, got, err)
		}
		if err := got.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAmountInvalid(t *testing.T) {
	for _, value := range []string{
		"", "0", "0000.000", "-1", "+1", "1e2", "1e-6", "1.", ".1", "1.2.3",
		" 1", "1 ", "NaN", "１２", strings.Repeat("9", 79),
		"0." + strings.Repeat("0", 38) + "1", strings.Repeat("1", 129),
	} {
		if _, err := NewAmount("USDT", value); err == nil {
			t.Errorf("invalid amount accepted: %q", value)
		}
	}
	if _, err := NewAmount("bad currency", "1"); err == nil {
		t.Fatal("invalid asset accepted")
	}
	if err := (Amount{Currency: "USDT", Value: "1.0"}).Validate(); err == nil {
		t.Fatal("noncanonical amount accepted")
	}
	if err := (Amount{Currency: "USDT", Value: "0"}).Validate(); err == nil {
		t.Fatal("zero amount accepted")
	}
}
