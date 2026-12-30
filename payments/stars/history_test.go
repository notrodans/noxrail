package stars

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	payments "github.com/notrodans/noxrail/payments/core"
)

func TestHistoryPages(t *testing.T) {
	c := clientWithCaller(t, func(_ context.Context, url string, req *telegoapi.RequestData) (*telegoapi.Response, error) {
		var p telego.GetStarTransactionsParams
		if err := json.Unmarshal(req.BodyRaw, &p); err != nil || p.Offset != 7 || p.Limit != 100 || !strings.HasSuffix(url, "/getStarTransactions") {
			t.Fatalf("unexpected native request %+v %v", p, err)
		}
		return &telegoapi.Response{Ok: true, Result: []byte(`{"transactions":[]}`)}, nil
	})
	if page, err := c.History(t.Context(), 7, 100); err != nil || page == nil || len(page) != 0 {
		t.Fatalf("empty terminal page %+v: %v", page, err)
	}
	c = clientWithCaller(t, nil)
	for _, params := range [][2]int{{-1, 100}, {0, 0}, {0, 101}} {
		if _, err := c.History(t.Context(), params[0], params[1]); err == nil {
			t.Fatal("invalid page request accepted")
		}
	}
	for _, bad := range []string{`null`, `{}`, `{"transactions":null}`, `{"transactions":[{},{}]}`, `{"transactions":[{"source":{"type":"future_partner"}}]}`} {
		c = clientWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) {
			return &telegoapi.Response{Ok: true, Result: []byte(bad)}, nil
		})
		if page, err := c.History(t.Context(), 0, 1); err == nil || page != nil {
			t.Fatalf("invalid page accepted: %+v %v", page, err)
		}
	}
	cause := errors.New("read failure")
	c = clientWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) { return nil, cause })
	if _, err := c.History(t.Context(), 0, 1); !errors.Is(err, cause) {
		t.Fatalf("lost history error: %v", err)
	}
}

func incoming() telego.StarTransaction {
	return telego.StarTransaction{ID: "charge", Amount: 100, Date: 1700000002, Source: &telego.TransactionPartnerUser{Type: "user", TransactionType: "invoice_payment", User: telego.User{ID: 42}, InvoicePayload: "intent-A"}}
}

func TestHistoryObservations(t *testing.T) {
	c := clientWithCaller(t, nil)
	update, err := c.Receipt(paymentMessage())
	if err != nil {
		t.Fatal(err)
	}
	observation, err := c.Observe(incoming())
	if err != nil || observation.Refund != nil || observation.Receipt == nil || !observation.Receipt.Compatible(update) || observation.Receipt.Source != SourceHistory {
		t.Fatalf("incoming evidence %+v: %v", observation, err)
	}
	outgoing := incoming()
	outgoing.Source, outgoing.Receiver = nil, outgoing.Source
	observation, err = c.Observe(outgoing)
	if err != nil || observation.Receipt != nil || observation.Refund == nil || !observation.Refund.FullRefund(update) || observation.Refund.ID != update.Key.ID || observation.Refund.Source != SourceHistory {
		t.Fatalf("outgoing evidence %+v: %v", observation, err)
	}
	incomplete := incoming()
	incomplete.Source.(*telego.TransactionPartnerUser).InvoicePayload = ""
	observation, err = c.Observe(incomplete)
	if err != nil || observation.Receipt == nil || observation.Receipt.ClaimedIntent != "" {
		t.Fatalf("missing correlation should remain incomplete: %+v %v", observation, err)
	}
	if match, err := payments.MatchReceipt(validIntent(c), nil, *observation.Receipt); err != nil || match != payments.Incomplete {
		t.Fatalf("match %v: %v", match, err)
	}
}

func TestAmbiguousHistoryDoesNotManufactureInvoiceEvidence(t *testing.T) {
	c := clientWithCaller(t, nil)
	for name, mutate := range map[string]func(*telego.StarTransaction){
		"unknown direction":  func(x *telego.StarTransaction) { x.Source = nil },
		"nonuser":            func(x *telego.StarTransaction) { x.Source = &telego.TransactionPartnerFragment{} },
		"wrong partner type": func(x *telego.StarTransaction) { x.Source.(*telego.TransactionPartnerUser).Type = "other" },
		"gift": func(x *telego.StarTransaction) {
			x.Source.(*telego.TransactionPartnerUser).TransactionType = "gift_purchase"
		},
		"unrelated debit": func(x *telego.StarTransaction) { x.Source = nil; x.Receiver = &telego.TransactionPartnerTelegramAds{} },
		"paid media": func(x *telego.StarTransaction) {
			x.Source.(*telego.TransactionPartnerUser).TransactionType = "paid_media_payment"
		},
		"recurring": func(x *telego.StarTransaction) {
			x.Source.(*telego.TransactionPartnerUser).SubscriptionPeriod = 2592000
		},
		"affiliate": func(x *telego.StarTransaction) {
			x.Source.(*telego.TransactionPartnerUser).Affiliate = &telego.AffiliateInfo{}
		},
		"fraction":      func(x *telego.StarTransaction) { x.NanostarAmount = 999999999 },
		"zero":          func(x *telego.StarTransaction) { x.Amount = 0 },
		"negative":      func(x *telego.StarTransaction) { x.Amount = -100 },
		"unknown payer": func(x *telego.StarTransaction) { x.Source.(*telego.TransactionPartnerUser).User.ID = 0 },
		"bot payer":     func(x *telego.StarTransaction) { x.Source.(*telego.TransactionPartnerUser).User.IsBot = true },
	} {
		t.Run(name, func(t *testing.T) {
			tx := incoming()
			mutate(&tx)
			if o, err := c.Observe(tx); err != nil || o != (Observation{}) {
				t.Fatalf("unsupported evidence %+v %v", o, err)
			}
		})
	}
	for name, mutate := range map[string]func(*telego.StarTransaction){
		"both directions":   func(x *telego.StarTransaction) { x.Receiver = x.Source },
		"fraction overflow": func(x *telego.StarTransaction) { x.NanostarAmount = 1000000000 },
		"negative fraction": func(x *telego.StarTransaction) { x.NanostarAmount = -1 },
		"bad charge":        func(x *telego.StarTransaction) { x.ID = "" },
		"bad refund date":   func(x *telego.StarTransaction) { x.Receiver = x.Source; x.Source = nil; x.Date = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			tx := incoming()
			mutate(&tx)
			if o, err := c.Observe(tx); err == nil || o != (Observation{}) {
				t.Fatalf("malformed evidence %+v %v", o, err)
			}
		})
	}
}
