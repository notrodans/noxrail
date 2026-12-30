package xrocket_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	payments "github.com/notrodans/noxrail/payments/core"
	"github.com/notrodans/noxrail/payments/xrocket"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestPublicOfflineTransport(t *testing.T) {
	for _, tc := range []struct {
		env  xrocket.Environment
		host string
	}{
		{xrocket.Live, "pay.api.xrocket.exchange"},
		{xrocket.Testnet, "pay.api.testnet.xrocket.exchange"},
	} {
		t.Run(string(tc.env), func(t *testing.T) {
			calls := 0
			client, err := xrocket.NewWithTransport(t.Context(), tc.env, "fixture", transportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Scheme != "https" || req.URL.Host != tc.host || req.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatalf("unexpected provider scope %s", req.URL)
				}
				var body string
				switch req.URL.Path {
				case "/api/v1/app-info":
					body = `{"id":"merchant"}`
				case "/api/v1/invoices":
					body = `{"id":"invoice","clientInvoiceId":"intent","priceAmount":"10","priceCurrency":"USDT","links":{"telegramBotLink":"https://t.me/xRocket?start=invoice"}}`
				default:
					t.Fatalf("unexpected path %s", req.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			intent := payments.Intent{ID: "intent", Account: client.Account(), Quote: payments.Amount{Currency: "USDT", Value: "10"}}
			invoice, err := client.CreateInvoice(t.Context(), intent, 0)
			if err != nil || calls != 2 || !invoice.Fact.Matches(intent) || invoice.Fact.Account.Environment != string(tc.env) {
				t.Fatalf("invoice %+v / %d calls: %v", invoice, calls, err)
			}
		})
	}
}
