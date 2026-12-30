package payments

import (
	"testing"
	"time"
)

func fixture() (Intent, Invoice, Receipt) {
	account := Account{Provider: "stars", Environment: "test", Merchant: "123"}
	quote := Amount{Currency: "XTR", Value: "7"}
	intent := Intent{ID: "intent-a", Account: account, Quote: quote, Payer: "456"}
	invoice := Invoice{IntentID: intent.ID, Account: account, Quote: quote, CheckoutURL: "https://example.test/invoice", ExternalID: "invoice-a"}
	receipt := Receipt{
		Key: PaymentKey{Account: account, ID: "charge-a"}, ClaimedIntent: intent.ID,
		InvoiceID: "invoice-a", Payer: intent.Payer, Amount: quote,
		OccurredAt: time.Unix(1000, 0).UTC(), Source: "webhook",
	}
	return intent, invoice, receipt
}

func TestMatchReceipt(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*Intent, **Invoice, *Receipt)
		want   Match
	}{
		{"exact", func(*Intent, **Invoice, *Receipt) {}, Matched},
		{"different merchant", func(_ *Intent, _ **Invoice, r *Receipt) { r.Key.Account.Merchant = "other" }, Mismatched},
		{"different environment", func(_ *Intent, _ **Invoice, r *Receipt) { r.Key.Account.Environment = "live" }, Mismatched},
		{"different provider", func(_ *Intent, _ **Invoice, r *Receipt) { r.Key.Account.Provider = "other" }, Mismatched},
		{"different quote", func(_ *Intent, _ **Invoice, r *Receipt) { r.Amount.Value = "8" }, Mismatched},
		{"different asset", func(_ *Intent, _ **Invoice, r *Receipt) { r.Amount.Currency = "USDT" }, Mismatched},
		{"wrong intent", func(_ *Intent, _ **Invoice, r *Receipt) { r.ClaimedIntent = "intent-b" }, Mismatched},
		{"payer conflict", func(_ *Intent, _ **Invoice, r *Receipt) { r.Payer = "wrong" }, Mismatched},
		{"invoice conflict", func(_ *Intent, _ **Invoice, r *Receipt) { r.InvoiceID = "other-invoice" }, Mismatched},
		{"missing claim", func(_ *Intent, _ **Invoice, r *Receipt) { r.ClaimedIntent = "" }, Incomplete},
		{"missing payer", func(_ *Intent, _ **Invoice, r *Receipt) { r.Payer = "" }, Incomplete},
		{"missing invoice", func(_ *Intent, _ **Invoice, r *Receipt) { r.InvoiceID = "" }, Incomplete},
		{"unbound external invoice", func(_ *Intent, i **Invoice, _ *Receipt) { *i = nil }, Incomplete},
		{"stars no external ID", func(_ *Intent, i **Invoice, r *Receipt) { (*i).ExternalID, r.InvoiceID = "", "" }, Matched},
		{"stars before link reply", func(_ *Intent, i **Invoice, r *Receipt) { *i, r.InvoiceID = nil, "" }, Matched},
		{"unconstrained payer", func(i *Intent, _ **Invoice, r *Receipt) { i.Payer, r.Payer = "", "" }, Matched},
		{"known unconstrained payer", func(i *Intent, _ **Invoice, _ *Receipt) { i.Payer = "" }, Matched},
		{"conflict precedes missing claim", func(_ *Intent, _ **Invoice, r *Receipt) { r.ClaimedIntent, r.InvoiceID = "", "other-invoice" }, Mismatched},
		{"provider ID missing from binding", func(_ *Intent, i **Invoice, _ *Receipt) { (*i).ExternalID = "" }, Incomplete},
	} {
		t.Run(tt.name, func(t *testing.T) {
			intent, bound, receipt := fixture()
			invoice := &bound
			tt.change(&intent, &invoice, &receipt)
			match, err := MatchReceipt(intent, invoice, receipt)
			if err != nil || match != tt.want {
				t.Fatalf("match = %q, %v, want %q", match, err, tt.want)
			}
		})
	}
}

func TestInvalidFacts(t *testing.T) {
	intent, invoice, receipt := fixture()
	for _, tt := range []struct {
		name   string
		change func(*Intent, *Invoice, *Receipt)
	}{
		{"empty intent", func(i *Intent, _ *Invoice, _ *Receipt) { i.ID = "" }},
		{"invalid account", func(i *Intent, _ *Invoice, _ *Receipt) { i.Account.Merchant = "" }},
		{"invalid expected payer", func(i *Intent, _ *Invoice, _ *Receipt) { i.Payer = "\x00" }},
		{"noncanonical quote", func(i *Intent, _ *Invoice, _ *Receipt) { i.Quote.Value = "7.0" }},
		{"empty receipt ID", func(_ *Intent, _ *Invoice, r *Receipt) { r.Key.ID = "" }},
		{"invalid receipt time", func(_ *Intent, _ *Invoice, r *Receipt) { r.OccurredAt = time.Time{} }},
		{"invalid receipt account", func(_ *Intent, _ *Invoice, r *Receipt) { r.Key.Account.Provider = "??" }},
		{"invalid quote", func(_ *Intent, _ *Invoice, r *Receipt) { r.Amount.Value = "NaN" }},
		{"invalid source", func(_ *Intent, _ *Invoice, r *Receipt) { r.Source = "" }},
		{"invalid invoice", func(_ *Intent, i *Invoice, _ *Receipt) { i.CheckoutURL = "" }},
		{"invalid invoice expiry", func(_ *Intent, i *Invoice, _ *Receipt) { i.ExpiresAt = time.Unix(1, 1) }},
		{"invoice account invalid", func(_ *Intent, i *Invoice, _ *Receipt) { i.Account.Environment = "" }},
		{"incorrect binding", func(_ *Intent, i *Invoice, _ *Receipt) { i.IntentID = "intent-b" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			i, inv, r := intent, invoice, receipt
			tt.change(&i, &inv, &r)
			if _, err := MatchReceipt(i, &inv, r); err == nil {
				t.Fatal("invalid evidence passed")
			}
		})
	}
}

func TestCompatibleReceiptObservations(t *testing.T) {
	_, _, webhook := fixture()
	history := webhook
	history.Source = "history"
	history.OccurredAt = history.OccurredAt.Add(time.Second)
	history.InvoiceID = ""
	history.Payer = ""
	if !history.Compatible(webhook) || !webhook.Compatible(history) {
		t.Fatal("optional history fields manufactured a contradiction")
	}
	for _, change := range []func(*Receipt){
		func(r *Receipt) { r.Key.ID = "different" },
		func(r *Receipt) { r.Key.Account.Merchant = "other" },
		func(r *Receipt) { r.ClaimedIntent = "other" },
		func(r *Receipt) { r.InvoiceID = "other" },
		func(r *Receipt) { r.Payer = "other" },
		func(r *Receipt) { r.Amount.Value = "8" },
	} {
		r := webhook
		change(&r)
		if webhook.Compatible(r) {
			t.Fatal("contradictory receipt considered compatible")
		}
	}
}

func TestRefundPhysicalIdentity(t *testing.T) {
	if (Refund{}).FullRefund(Receipt{}) {
		t.Fatal("zero values matched")
	}
	_, _, receipt := fixture()
	refund := Refund{Key: receipt.Key, ID: receipt.Key.ID, Amount: receipt.Amount, OccurredAt: receipt.OccurredAt, Source: "history"}
	if err := refund.Validate(); err != nil || !refund.FullRefund(receipt) {
		t.Fatalf("valid refund: %v", err)
	}
	for _, change := range []func(*Refund){
		func(r *Refund) { r.Key.ID = "other" },
		func(r *Refund) { r.Amount.Value = "6" },
		func(r *Refund) { r.Key.Account.Environment = "live" },
	} {
		r := refund
		change(&r)
		if r.FullRefund(receipt) {
			t.Fatal("unrelated refund matched")
		}
	}
	for _, change := range []func(*Refund){
		func(r *Refund) { r.ID = "" },
		func(r *Refund) { r.Key.Account.Merchant = "" },
		func(r *Refund) { r.Amount.Value = "0" },
		func(r *Refund) { r.OccurredAt = time.Time{} },
		func(r *Refund) { r.Source = "?" },
	} {
		r := refund
		change(&r)
		if err := r.Validate(); err == nil {
			t.Fatal("invalid refund accepted")
		}
	}
}
