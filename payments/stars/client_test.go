package stars

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	payments "github.com/notrodans/noxrail/payments/core"
)

// A fake credential used only by in-process callers and loopback fixtures.
const fakeToken = "123:" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

const verifiedMerchant = `{"id":123,"is_bot":true,"first_name":"fixture"}`

type callerFunc func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error)

func (f callerFunc) Call(ctx context.Context, url string, data *telegoapi.RequestData) (*telegoapi.Response, error) {
	return f(ctx, url, data)
}

func botWithCaller(t *testing.T, call callerFunc) *telego.Bot {
	t.Helper()
	bot, err := telego.NewBot(fakeToken, telego.WithAPICaller(call), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func clientWithCaller(t *testing.T, call callerFunc) *Client {
	t.Helper()
	bot := botWithCaller(t, func(ctx context.Context, url string, request *telegoapi.RequestData) (*telegoapi.Response, error) {
		if strings.HasSuffix(url, "/getMe") {
			return &telegoapi.Response{Ok: true, Result: []byte(verifiedMerchant)}, nil
		}
		if call == nil {
			t.Fatalf("unexpected provider call %s", url)
		}
		return call(ctx, url, request)
	})
	client, err := New(t.Context(), bot, Testnet)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func validIntent(c *Client) payments.Intent {
	return payments.Intent{ID: "intent-A", Account: c.Account(), Quote: payments.Amount{Currency: Currency, Value: "100"}, Payer: "42"}
}

func TestNew(t *testing.T) {
	cause := errors.New("connection failed")
	for _, tc := range []struct {
		name, result string
		cause        error
	}{
		{"nil result", "null", nil},
		{"nonbot", `{"id":123,"is_bot":false}`, nil},
		{"zero", `{"id":0,"is_bot":true}`, nil},
		{"out of range", `{"id":4503599627370496,"is_bot":true}`, nil},
		{"transport", "", cause},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bot := botWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) {
				return &telegoapi.Response{Ok: true, Result: []byte(tc.result)}, tc.cause
			})
			c, err := New(t.Context(), bot, Production)
			if c != nil || err == nil || tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("client %v, error %v", c, err)
			}
		})
	}
	if _, err := New(t.Context(), nil, Production); err == nil {
		t.Fatal("nil bot accepted")
	}
	bot := botWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) {
		t.Fatal("invalid environment called provider")
		return nil, nil
	})
	if _, err := New(t.Context(), bot, "unknown"); err == nil {
		t.Fatal("invalid environment accepted")
	}
	client := clientWithCaller(t, nil)
	if got := client.Account(); got != (payments.Account{Provider: Provider, Environment: Testnet, Merchant: "123"}) {
		t.Fatal(got)
	}
}

func TestCreateInvoice(t *testing.T) {
	for _, link := range []string{"https://t.me/$ab_C-1", "https://t.me/invoice/ab_C-1"} {
		t.Run(link, func(t *testing.T) {
			calls := 0
			payload := strings.Repeat("é", 64) // exactly 128 UTF-8 bytes
			client := clientWithCaller(t, func(_ context.Context, endpoint string, request *telegoapi.RequestData) (*telegoapi.Response, error) {
				calls++
				var got telego.CreateInvoiceLinkParams
				if err := json.Unmarshal(request.BodyRaw, &got); err != nil {
					t.Fatal(err)
				}
				want := telego.CreateInvoiceLinkParams{Title: strings.Repeat("é", 32), Description: strings.Repeat("d", 255), Payload: payload, Currency: Currency,
					Prices: []telego.LabeledPrice{{Label: strings.Repeat("é", 32), Amount: 100}}}
				if !strings.HasSuffix(endpoint, "/createInvoiceLink") || !reflect.DeepEqual(got, want) {
					t.Fatalf("native request %v; want %v", got, want)
				}
				return &telegoapi.Response{Ok: true, Result: []byte(strconv.Quote(link))}, nil
			})
			intent := validIntent(client)
			intent.ID = payload
			invoice, err := client.CreateInvoice(t.Context(), intent, strings.Repeat("é", 32), strings.Repeat("d", 255))
			if err != nil || calls != 1 || !invoice.Matches(intent) || invoice.CheckoutURL != link || invoice.ExternalID != "" || !invoice.ExpiresAt.IsZero() {
				t.Fatalf("invoice %+v, calls %d, error %v", invoice, calls, err)
			}
		})
	}
}

func TestInvalidInvoiceTermsNeverDispatch(t *testing.T) {
	c := clientWithCaller(t, nil)
	for name, mutate := range map[string]func(*payments.Intent){
		"long payload":      func(i *payments.Intent) { i.ID = strings.Repeat("é", 65) },
		"wrong merchant":    func(i *payments.Intent) { i.Account.Merchant = "124" },
		"wrong environment": func(i *payments.Intent) { i.Account.Environment = Production },
		"wrong provider":    func(i *payments.Intent) { i.Account.Provider = "xrocket" },
		"wrong currency":    func(i *payments.Intent) { i.Quote.Currency = "USDT" },
		"fraction":          func(i *payments.Intent) { i.Quote.Value = "1.1" },
		"overflow":          func(i *payments.Intent) { i.Quote.Value = strconv.FormatUint(uint64(math.MaxInt)+1, 10) },
		"zero":              func(i *payments.Intent) { i.Quote.Value = "0" },
		"noncanonical":      func(i *payments.Intent) { i.Quote.Value = "0100" },
		"wrong payer":       func(i *payments.Intent) { i.Payer = "+42" },
		"negative payer":    func(i *payments.Intent) { i.Payer = "-1" },
		"large payer":       func(i *payments.Intent) { i.Payer = "4503599627370496" },
	} {
		t.Run(name, func(t *testing.T) {
			intent := validIntent(c)
			mutate(&intent)
			if invoice, err := c.CreateInvoice(t.Context(), intent, "title", "description"); err == nil || invoice != (payments.Invoice{}) {
				t.Fatalf("invoice %+v, error %v", invoice, err)
			}
		})
	}
	for _, bad := range []struct{ title, desc string }{{"", "d"}, {"t", " "}, {strings.Repeat("X", 33), "d"}, {"t", strings.Repeat("Y", 256)}, {"\xff", "d"}} {
		if _, err := c.CreateInvoice(t.Context(), validIntent(c), bad.title, bad.desc); err == nil {
			t.Fatalf("invalid text accepted: %+v", bad)
		}
	}
}

func TestInvoiceResponses(t *testing.T) {
	for _, bad := range []string{"", "http://t.me/$abc", "https://other.invalid/$abc", "https://t.me:443/$abc", "https://user@t.me/$abc",
		"https://t.me/$abc?x=1", "https://t.me/$abc?", "https://t.me/$abc#", "https://t.me/$abc/def", "https://t.me/$abc%2Fdef",
		"https://t.me/$..", "https://t.me/$.", "https://t.me/$", "https://t.me/username", "https://t.me/invoice/abc%20def", ":bad", "https://t.me/$" + strings.Repeat("a", 2048)} {
		c := clientWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) {
			return &telegoapi.Response{Ok: true, Result: []byte(strconv.Quote(bad))}, nil
		})
		if _, err := c.CreateInvoice(t.Context(), validIntent(c), "title", "desc"); err == nil {
			t.Fatalf("accepted invalid link %q", bad)
		}
	}
	c := clientWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) {
		return &telegoapi.Response{Ok: true, Result: []byte("null")}, nil
	})
	if _, err := c.CreateInvoice(t.Context(), validIntent(c), "title", "desc"); err == nil {
		t.Fatal("missing link accepted")
	}
	cause := errors.New("lost response")
	calls := 0
	c = clientWithCaller(t, func(context.Context, string, *telegoapi.RequestData) (*telegoapi.Response, error) {
		calls++
		return nil, cause
	})
	if _, err := c.CreateInvoice(t.Context(), validIntent(c), "title", "desc"); !errors.Is(err, cause) || calls != 1 {
		t.Fatalf("lost cause or retried: %v, calls=%d", err, calls)
	}
}

func TestPreCheckoutFinancialTerms(t *testing.T) {
	c := clientWithCaller(t, nil)
	intent := validIntent(c)
	query := telego.PreCheckoutQuery{ID: "q", From: telego.User{ID: 42}, Currency: Currency, TotalAmount: 100, InvoicePayload: intent.ID}
	if ok, err := c.CheckPreCheckout(intent, &query); !ok || err != nil {
		t.Fatalf("valid query rejected: %v %v", ok, err)
	}
	for name, mutate := range map[string]func(*telego.PreCheckoutQuery){
		"missing id":     func(q *telego.PreCheckoutQuery) { q.ID = "" },
		"wrong currency": func(q *telego.PreCheckoutQuery) { q.Currency = "USD" },
		"wrong amount":   func(q *telego.PreCheckoutQuery) { q.TotalAmount++ },
		"wrong payload":  func(q *telego.PreCheckoutQuery) { q.InvoicePayload = "other" },
		"wrong payer":    func(q *telego.PreCheckoutQuery) { q.From.ID++ },
		"bot payer":      func(q *telego.PreCheckoutQuery) { q.From.IsBot = true },
		"no payer":       func(q *telego.PreCheckoutQuery) { q.From.ID = 0 },
		"shipping":       func(q *telego.PreCheckoutQuery) { q.ShippingOptionID = "other" },
		"order info":     func(q *telego.PreCheckoutQuery) { q.OrderInfo = &telego.OrderInfo{} },
	} {
		t.Run(name, func(t *testing.T) {
			bad := query
			mutate(&bad)
			if ok, err := c.CheckPreCheckout(intent, &bad); ok || err != nil {
				t.Fatalf("mismatch accepted: %v %v", ok, err)
			}
		})
	}
	if ok, err := c.CheckPreCheckout(intent, nil); ok || err != nil {
		t.Fatalf("nil query accepted: %v %v", ok, err)
	}
	intent.Payer = ""
	if ok, err := c.CheckPreCheckout(intent, &query); !ok || err != nil {
		t.Fatalf("unrestricted payer rejected: %v %v", ok, err)
	}
	intent.Quote.Value = "0"
	if ok, err := c.CheckPreCheckout(intent, &query); ok || err == nil {
		t.Fatalf("invalid intent accepted: %v %v", ok, err)
	}
}

func TestNativeHTTPFlow(t *testing.T) {
	// The same native Telego bot performs checkout, pre-checkout response,
	// history and refund dispatch. No real Telegram credentials or network.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var result string
		switch strings.TrimPrefix(r.URL.Path, "/bot"+fakeToken+"/test/") {
		case "getMe":
			result = verifiedMerchant
		case "createInvoiceLink":
			result = `"https://t.me/$abc"`
		case "answerPreCheckoutQuery":
			result = `true`
		case "getStarTransactions":
			result = `{"transactions":[{"id":"charge","amount":100,"date":1700000000,"source":{"type":"user","transaction_type":"invoice_payment","user":{"id":42,"is_bot":false,"first_name":"buyer"},"invoice_payload":"intent-A"}}]}`
		case "refundStarPayment":
			var params telego.RefundStarPaymentParams
			if err := json.NewDecoder(r.Body).Decode(&params); err != nil || params.UserID != 42 || params.TelegramPaymentChargeID != "charge" {
				t.Errorf("unexpected refund request %+v: %v", params, err)
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			result = `true`
		default:
			t.Errorf("unexpected API endpoint")
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if _, err := fmt.Fprintf(w, `{"ok":true,"result":%s}`, result); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	bot, err := telego.NewBot(fakeToken, telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()), telego.WithTestServerPath(), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(t.Context(), bot, Testnet)
	if err != nil {
		t.Fatal(err)
	}
	intent := validIntent(c)
	invoice, err := c.CreateInvoice(t.Context(), intent, "title", "description")
	if err != nil {
		t.Fatal(err)
	}
	query := &telego.PreCheckoutQuery{ID: "q", From: telego.User{ID: 42}, Currency: Currency, TotalAmount: 100, InvoicePayload: intent.ID}
	ok, err := c.CheckPreCheckout(intent, query)
	if err != nil || !ok {
		t.Fatalf("pre-checkout: %v %v", ok, err)
	}
	if err := bot.AnswerPreCheckoutQuery(t.Context(), &telego.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: query.ID, Ok: true}); err != nil {
		t.Fatal(err)
	}
	page, err := c.History(t.Context(), 0, 100)
	if err != nil || len(page) != 1 {
		t.Fatalf("page %+v: %v", page, err)
	}
	observation, err := c.Observe(page[0])
	if err != nil || observation.Receipt == nil {
		t.Fatalf("receipt %+v: %v", observation, err)
	}
	if match, err := payments.MatchReceipt(intent, &invoice, *observation.Receipt); err != nil || match != payments.Matched {
		t.Fatalf("match %v: %v", match, err)
	}
	params, err := c.RefundParams(*observation.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := bot.RefundStarPayment(t.Context(), params); err != nil {
		t.Fatal(err)
	}
}
