package stars

import (
	"testing"
	"time"

	"github.com/mymmrac/telego"
	payments "github.com/notrodans/noxrail/payments/core"
)

func paymentMessage() *telego.Message {
	return &telego.Message{Date: 1700000000, From: &telego.User{ID: 42}, Chat: telego.Chat{ID: 42},
		SuccessfulPayment: &telego.SuccessfulPayment{Currency: Currency, TotalAmount: 100, InvoicePayload: "intent-A", TelegramPaymentChargeID: "charge", ProviderPaymentChargeID: "different"}}
}

func refundMessage() *telego.Message {
	return &telego.Message{Date: 1700000001, From: &telego.User{ID: 123, IsBot: true},
		RefundedPayment: &telego.RefundedPayment{Currency: Currency, TotalAmount: 100, InvoicePayload: "intent-A", TelegramPaymentChargeID: "charge", ProviderPaymentChargeID: "different"}}
}

func TestReceiptAndRefund(t *testing.T) {
	c := clientWithCaller(t, nil)
	r, err := c.Receipt(paymentMessage())
	want := payments.Receipt{Key: payments.PaymentKey{Account: c.Account(), ID: "charge"}, ClaimedIntent: "intent-A", Payer: "42", Amount: payments.Amount{Currency: Currency, Value: "100"}, OccurredAt: time.Unix(1700000000, 0).UTC(), Source: SourceUpdate}
	if err != nil || want != r {
		t.Fatalf("receipt %+v, want %+v: %v", r, want, err)
	}
	refund, err := c.Refund(refundMessage())
	if err != nil || refund.Key != r.Key || refund.ID != r.Key.ID || refund.Source != SourceUpdate || !refund.FullRefund(r) || refund.OccurredAt != time.Unix(1700000001, 0).UTC() {
		t.Fatalf("refund %+v: %v", refund, err)
	}
	params, err := c.RefundParams(r)
	if err != nil || params.UserID != 42 || params.TelegramPaymentChargeID != "charge" {
		t.Fatalf("params %+v: %v", params, err)
	}
}

func TestMissingPayerIsNotInferredFromChat(t *testing.T) {
	c := clientWithCaller(t, nil)
	for _, change := range []func(*telego.Message){
		func(m *telego.Message) { m.From = nil },
		func(m *telego.Message) { m.From.IsBot = true },
		func(m *telego.Message) { m.From.ID = 1 << 52 },
		func(m *telego.Message) { m.SenderChat = &telego.Chat{ID: -1} },
	} {
		m := paymentMessage()
		change(m)
		r, err := c.Receipt(m)
		if err != nil || r.Payer != "" {
			t.Fatalf("fabricated payer: %+v %v", r, err)
		}
		if match, err := payments.MatchReceipt(validIntent(c), nil, r); err != nil || match != payments.Incomplete {
			t.Fatalf("match %v: %v", match, err)
		}
	}
}

func TestInvalidPaymentAndRefundEvidence(t *testing.T) {
	c := clientWithCaller(t, nil)
	if _, err := c.Receipt(nil); err == nil {
		t.Fatal("nil payment accepted")
	}
	if _, err := c.Refund(nil); err == nil {
		t.Fatal("nil refund accepted")
	}
	for name, change := range map[string]func(*telego.Message){
		"missing payment":     func(m *telego.Message) { m.SuccessfulPayment = nil },
		"two effects":         func(m *telego.Message) { m.RefundedPayment = refundMessage().RefundedPayment },
		"business":            func(m *telego.Message) { m.BusinessConnectionID = "other" },
		"forward":             func(m *telego.Message) { m.ForwardOrigin = &telego.MessageOriginUser{} },
		"currency":            func(m *telego.Message) { m.SuccessfulPayment.Currency = "USD" },
		"recurring":           func(m *telego.Message) { m.SuccessfulPayment.IsRecurring = true },
		"first recurring":     func(m *telego.Message) { m.SuccessfulPayment.IsFirstRecurring = true },
		"subscription expiry": func(m *telego.Message) { m.SuccessfulPayment.SubscriptionExpirationDate = 1 },
		"shipping":            func(m *telego.Message) { m.SuccessfulPayment.ShippingOptionID = "x" },
		"order info":          func(m *telego.Message) { m.SuccessfulPayment.OrderInfo = &telego.OrderInfo{} },
		"zero amount":         func(m *telego.Message) { m.SuccessfulPayment.TotalAmount = 0 },
		"negative amount":     func(m *telego.Message) { m.SuccessfulPayment.TotalAmount = -1 },
		"bad charge id":       func(m *telego.Message) { m.SuccessfulPayment.TelegramPaymentChargeID = "" },
		"missing date":        func(m *telego.Message) { m.Date = 0 },
		"date overflow":       func(m *telego.Message) { m.Date = 253402300800 },
	} {
		t.Run(name, func(t *testing.T) {
			m := paymentMessage()
			change(m)
			if r, err := c.Receipt(m); err == nil || r != (payments.Receipt{}) {
				t.Fatalf("invalid payment accepted: %+v %v", r, err)
			}
		})
	}
	for name, change := range map[string]func(*telego.Message){
		"missing refund": func(m *telego.Message) { m.RefundedPayment = nil },
		"two effects":    func(m *telego.Message) { m.SuccessfulPayment = paymentMessage().SuccessfulPayment },
		"business":       func(m *telego.Message) { m.BusinessConnectionID = "other" },
		"forward":        func(m *telego.Message) { m.ForwardOrigin = &telego.MessageOriginUser{} },
		"currency":       func(m *telego.Message) { m.RefundedPayment.Currency = "USD" },
		"zero amount":    func(m *telego.Message) { m.RefundedPayment.TotalAmount = 0 },
		"bad charge id":  func(m *telego.Message) { m.RefundedPayment.TelegramPaymentChargeID = "" },
		"missing date":   func(m *telego.Message) { m.Date = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			m := refundMessage()
			change(m)
			if r, err := c.Refund(m); err == nil || r != (payments.Refund{}) {
				t.Fatalf("invalid refund accepted: %+v %v", r, err)
			}
		})
	}
}

func TestRefundRequiresReceiptFromSameAccountAndKnownPayer(t *testing.T) {
	c := clientWithCaller(t, nil)
	original, err := c.Receipt(paymentMessage())
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*payments.Receipt){
		"invalid receipt":       func(r *payments.Receipt) { r.Key.ID = "" },
		"different bot":         func(r *payments.Receipt) { r.Key.Account.Merchant = "124" },
		"different environment": func(r *payments.Receipt) { r.Key.Account.Environment = Production },
		"invalid amount":        func(r *payments.Receipt) { r.Amount.Value = "1.1" },
		"missing payer":         func(r *payments.Receipt) { r.Payer = "" },
		"invalid payer":         func(r *payments.Receipt) { r.Payer = "0042" },
	} {
		t.Run(name, func(t *testing.T) {
			r := original
			change(&r)
			if params, err := c.RefundParams(r); err == nil || params != nil {
				t.Fatalf("invalid refund request: %+v %v", params, err)
			}
		})
	}
}
