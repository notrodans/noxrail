package xrocket

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	payments "github.com/notrodans/noxrail/payments/core"
)

const token = "fixture-token"
const invoiceJSON = `{"id":"inv","clientInvoiceId":"intent","priceAmount":"10.00","priceCurrency":"USDT","payCurrencies":["USDT"],"status":"paid","createdAt":"2026-04-29T10:00:00Z","expiresAt":"2026-04-29T11:00:00Z","links":{"telegramBotLink":"https://t.me/xRocket?start=inv"},"customer":{"telegramId":"99"}}`
const paymentJSON = `{"status":"paid","finalizedAt":"2026-04-29T10:30:00Z","payAmount":"10.00","payCurrency":"USDT","receiveAmount":"9.80","receiveCurrency":"USDT","transactions":[{"id":"tx","type":"internal","status":"confirmed","payAmount":"10","payCurrency":"USDT","createdAt":"2026-04-29T10:29:00Z"}]}`

func respond(w http.ResponseWriter, body string) { _, _ = io.WriteString(w, body) }
func fixture(t *testing.T, handler func(http.ResponseWriter, *http.Request)) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong authorization")
		}
		if r.URL.Path == "/api/v1/app-info" {
			respond(w, `{"id":"merchant"}`)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	c, err := newClient(t.Context(), Testnet, token, s.URL, s.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func intent(c *Client) payments.Intent {
	return payments.Intent{ID: "intent", Account: c.Account(), Quote: payments.Amount{Currency: "USDT", Value: "10"}}
}
func TestRecoveryAndReconciliation(t *testing.T) {
	var posts atomic.Int32
	var reads atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/invoices":
			posts.Add(1)
			var input map[string]any
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			if input["clientInvoiceId"] != "intent" || input["priceAmount"] != "10" || input["numPayments"] != float64(1) || input["priceCurrency"] != "USDT" || input["payoutCurrency"] != "USDT" || input["expiresIn"] != float64(3600000) || fmt.Sprint(input["payCurrencies"]) != "[USDT]" {
				t.Errorf("wrong request %v", input)
			}
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(201)
			respond(w, `{"id":"inv"`)
		case "/api/v1/invoice":
			if r.URL.Query().Get("clientInvoiceId") != "intent" {
				t.Error("wrong lookup")
			}
			respond(w, invoiceJSON)
		case "/api/v1/invoice/payments":
			if r.URL.Query().Get("invoiceId") != "inv" || r.URL.Query().Get("limit") != "100" {
				t.Error("wrong payment lookup")
			}
			row := paymentJSON
			if reads.Add(1) == 2 {
				row = strings.Replace(row, `{"status":`, `{"id":"aggregate","status":`, 1)
			}
			respond(w, `{"items":[`+row+`],"pagination":{"next":null}}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	if _, err := c.CreateInvoice(t.Context(), intent(c), time.Hour); !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), "unexpected EOF") {
		t.Fatalf("lost cause %v", err)
	}
	restarted, err := newClient(t.Context(), Testnet, token, c.baseURL, c.http.Transport)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.CloseIdleConnections()
	invoice, err := restarted.Recover(t.Context(), intent(c))
	if err != nil {
		t.Fatal(err)
	}
	binding := invoice.Fact
	if !binding.Matches(intent(c)) {
		t.Fatalf("binding %+v", binding)
	}
	var previous *payments.Receipt
	for range 2 {
		page, err := restarted.Payments(t.Context(), invoice.Fact, nil, 100)
		if err != nil || len(page.Items) != 1 || page.Next != nil {
			t.Fatalf("page %+v %v", page, err)
		}
		fact, err := page.Receipt(0)
		if err != nil || fact == nil || fact.Key.ID != "internal:tx" || fact.Payer != "" || fact.Amount.Value != "10" {
			t.Fatalf("receipt %+v %v", fact, err)
		}
		if match, err := payments.MatchReceipt(intent(c), &binding, *fact); err != nil || match != payments.Matched {
			t.Fatalf("match %v %v", match, err)
		}
		if previous != nil && *previous != *fact {
			t.Fatal("aggregate ID changed physical identity")
		}
		previous = fact
	}
	if posts.Load() != 1 {
		t.Fatal("duplicate create")
	}
}

func TestCreateAndBinding(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) { respond(w, invoiceJSON) })
	invoice, err := c.CreateInvoice(t.Context(), intent(c), 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Invoice){
		"identity":      func(i *Invoice) { i.ClientInvoiceID = "wrong" },
		"min":           func(i *Invoice) { i.MinPayment = ptr("1") },
		"missing price": func(i *Invoice) { i.PriceAmount = nil },
		"bad price":     func(i *Invoice) { i.PriceAmount = ptr("-1") },
		"amount":        func(i *Invoice) { i.PriceAmount = ptr("11") },
		"currency":      func(i *Invoice) { i.PayCurrencies = []string{"TON"} },
		"missing link":  func(i *Invoice) { i.Links.TelegramBotLink = "" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := invoice
			change(&bad)
			if _, err := c.bind(intent(c), bad); err == nil {
				t.Fatal("invalid bind accepted")
			}
		})
	}
	for _, change := range []func(*payments.Intent){func(i *payments.Intent) { i.ID = "" }, func(i *payments.Intent) { i.ID = strings.Repeat("a", 101) }, func(i *payments.Intent) { i.Account.Merchant = "other" }} {
		bad := intent(c)
		change(&bad)
		if _, err := c.CreateInvoice(t.Context(), bad, 0); err == nil {
			t.Fatal("invalid create")
		}
		if _, err := c.Recover(t.Context(), bad); err == nil {
			t.Fatal("invalid recover")
		}
	}
	if _, err := c.CreateInvoice(t.Context(), intent(c), -1); err == nil {
		t.Fatal("bad expiry")
	}
	badFact := invoice.Fact
	badFact.Account.Merchant = "other"
	if _, err := c.Payments(t.Context(), badFact, nil, 100); err == nil {
		t.Fatal("unbound page")
	}
}
func ptr[T any](v T) *T { return &v }
func TestPaymentEvidence(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/invoice" {
			respond(w, invoiceJSON)
			return
		}
		respond(w, `{"items":[`+paymentJSON+`],"pagination":{"next":"cursor"}}`)
	})
	invoice, err := c.Recover(t.Context(), intent(c))
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Payments(t.Context(), invoice.Fact, ptr("old"), 100)
	if err != nil || page.Next == nil || *page.Next != "cursor" {
		t.Fatalf("page %+v %v", page, err)
	}
	if _, err := page.Receipt(-1); err == nil {
		t.Fatal("invalid index")
	}
	for name, change := range map[string]func(*Payment){
		"pending":        func(p *Payment) { p.Status = "pending" },
		"unfinalized":    func(p *Payment) { p.FinalizedAt = nil },
		"two tx":         func(p *Payment) { p.Transactions = append(p.Transactions, p.Transactions[0]) },
		"not confirmed":  func(p *Payment) { p.Transactions[0].Status = "confirming" },
		"missing id":     func(p *Payment) { p.Transactions[0].ID = "" },
		"missing amount": func(p *Payment) { p.Transactions[0].PayAmount = nil },
		"disagree gross": func(p *Payment) { p.Transactions[0].PayAmount = ptr("9") },
		"unknown kind":   func(p *Payment) { p.Transactions[0].Type = "new" },
		"internal with chain": func(p *Payment) {
			p.Transactions[0].Tx = &Blockchain{Network: "TON", TxHash: "hash", Amount: "10", Currency: "USDT", Status: "confirmed"}
		},
		"missing chain": func(p *Payment) { p.Transactions[0].Type = "blockchain" },
		"bad chain": func(p *Payment) {
			p.Transactions[0].Type = "blockchain"
			p.Transactions[0].Tx = &Blockchain{Network: "TON", TxHash: "hash", Status: "confirmed", Amount: "9", Currency: "USDT"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			var row Payment
			if err := json.Unmarshal([]byte(paymentJSON), &row); err != nil {
				t.Fatal(err)
			}
			change(&row)
			copy := page
			copy.Items = []Payment{row}
			if fact, err := copy.Receipt(0); err != nil || fact != nil {
				t.Fatalf("ambiguous fact %+v %v", fact, err)
			}
		})
	}
	for _, change := range []func(*Payment){func(p *Payment) { p.PayAmount = "bad" }, func(p *Payment) { p.Transactions[0].PayAmount = ptr("bad") }, func(p *Payment) {
		p.Transactions[0].Type = "blockchain"
		p.Transactions[0].Tx = &Blockchain{Network: "TON", TxHash: "hash", Status: "confirmed", Amount: "bad", Currency: "USDT"}
	}} {
		var row Payment
		_ = json.Unmarshal([]byte(paymentJSON), &row)
		change(&row)
		copy := page
		copy.Items = []Payment{row}
		if _, err := copy.Receipt(0); err == nil {
			t.Fatal("invalid amount accepted")
		}
	}
	row := page.Items[0]
	row.PayAmount = "12"
	tx := &row.Transactions[0]
	tx.PayAmount = ptr("12")
	tx.Type = "blockchain"
	tx.Tx = &Blockchain{Network: "TON", TxHash: "hash", Status: "confirmed", Amount: "12", Currency: "USDT"}
	tx.Payer = &Payer{TelegramID: "42"}
	page.Items = []Payment{row}
	fact, err := page.Receipt(0)
	if err != nil || fact == nil || fact.Payer != "42" || fact.Key.ID != "blockchain:tx" {
		t.Fatalf("fact %+v %v", fact, err)
	}
	if match, err := payments.MatchReceipt(intent(c), nil, *fact); err != nil || match != payments.Mismatched {
		t.Fatalf("true mismatched receipt lost %v %v", match, err)
	}
	tx.Payer.TelegramID = "00042"
	fact, err = page.Receipt(0)
	if err != nil || fact == nil || fact.Payer != "00042" {
		t.Fatal("provider payer identity was changed", fact, err)
	}
}

func TestChainEvidenceWithOptionalTransactionFields(t *testing.T) {
	const chainPayment = `{"status":"paid","finalizedAt":"2026-04-29T10:30:00Z","payAmount":"10.00","payCurrency":"USDT","receiveAmount":"9.80","receiveCurrency":"USDT","transactions":[{"id":"chain-1","type":"blockchain","status":"confirmed","tx":{"network":"TON","txHash":"fixture-hash","status":"confirmed","currency":"USDT","amount":"10"}}]}`
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/invoice" {
			respond(w, invoiceJSON)
			return
		}
		respond(w, `{"items":[`+chainPayment+`],"pagination":{"next":null}}`)
	})
	invoice, err := c.Recover(t.Context(), intent(c))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name             string
		amount, currency *string
		match            bool
	}{
		{name: "chain only", match: true},
		{name: "optional amount", amount: ptr("10.000"), match: true},
		{name: "optional currency", currency: ptr("USDT"), match: true},
		{name: "contradictory amount", amount: ptr("9")},
		{name: "contradictory currency", currency: ptr("TON")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page, err := c.Payments(t.Context(), invoice.Fact, nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			tx := &page.Items[0].Transactions[0]
			tx.PayAmount, tx.PayCurrency = tt.amount, tt.currency
			receipt, err := page.Receipt(0)
			if err != nil || (receipt != nil) != tt.match {
				t.Fatalf("receipt %+v, error %v", receipt, err)
			}
			if tt.match {
				match, err := payments.MatchReceipt(intent(c), &invoice.Fact, *receipt)
				if err != nil || match != payments.Matched || receipt.Key.ID != "blockchain:chain-1" {
					t.Fatalf("match %v, receipt %+v, error %v", match, receipt, err)
				}
			}
		})
	}
}

func sign(secret, stamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = io.WriteString(mac, stamp+".")
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
func TestWebhookHints(t *testing.T) {
	now := time.Unix(1800000000, 0)
	stamp := strconv.FormatInt(now.UnixMilli(), 10)
	v, err := NewWebhookVerifier("secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewWebhookVerifier(""); err == nil {
		t.Fatal("empty secret accepted")
	}
	body := []byte(`{"id":"delivery","type":"invoice","timestamp":"2026-04-29T10:30:00Z","data":{"event":"invoice_status_changed","invoice":{"id":"inv","clientInvoiceId":"intent"}}}`)
	hint, err := v.Verify(body, "v1", stamp, sign("secret", stamp, body), now)
	if err != nil || hint == nil || hint.DeliveryID != "delivery" || hint.InvoiceID != "inv" {
		t.Fatalf("hint %+v %v", hint, err)
	}
	later := now.Add(time.Minute)
	next := strconv.FormatInt(later.UnixMilli(), 10)
	again, err := v.Verify(body, "v1", next, sign("secret", next, body), later)
	if err != nil || *hint != *again {
		t.Fatal("retry changed hint identity")
	}
	// Signature verification uses the exact timestamp bytes, not its formatting.
	padded := "0" + stamp
	again, err = v.Verify(body, "v1", padded, sign("secret", padded, body), now)
	if err != nil || *hint != *again {
		t.Fatal("equivalent freshly signed timestamp rejected", err)
	}
	if _, err := v.Verify(body, "v1", padded, sign("secret", stamp, body), now); err == nil {
		t.Fatal("modified signed timestamp accepted")
	}
	payment := []byte(strings.ReplaceAll(strings.ReplaceAll(string(body), "delivery", "delivery2"), "invoice_status_changed", "payment_status_changed"))
	other, err := v.Verify(payment, "v1", stamp, sign("secret", stamp, payment), now)
	if err != nil || other == nil || other.DeliveryID == hint.DeliveryID {
		t.Fatal("distinct unordered hint lost")
	}
	for _, bad := range []struct{ version, ts, sig string }{{"v2", stamp, sign("secret", stamp, body)}, {"v1", stamp, "bad"}, {"v1", stamp, sign("other", stamp, body)}, {"v1", strconv.FormatInt(now.Add(-6*time.Minute).UnixMilli(), 10), sign("secret", stamp, body)}, {"v1", "x", ""}} {
		if _, err := v.Verify(body, bad.version, bad.ts, bad.sig, now); err == nil {
			t.Fatal("bad signature accepted")
		}
	}
	if _, err := (WebhookVerifier{}).Verify(body, "v1", stamp, sign("", stamp, body), now); err == nil {
		t.Fatal("zero verifier")
	}
	for _, raw := range []string{`{"type":"other"}`, `{"type":"invoice","data":{"event":"new"}}`} {
		b := []byte(raw)
		if h, err := v.Verify(b, "v1", stamp, sign("secret", stamp, b), now); err != nil || h != nil {
			t.Fatalf("unknown event %+v %v", h, err)
		}
	}
	for _, raw := range []string{`x`, `null`, `{"type":"invoice","data":{"event":"invoice_status_changed"}}`, `{"id":"bad` + string([]byte{0xff}) + `"}`} {
		b := []byte(raw)
		if _, err := v.Verify(b, "v1", stamp, sign("secret", stamp, b), now); err == nil {
			t.Fatal("malformed hint accepted")
		}
	}
	if strings.Contains(fmt.Sprintf("%#v", v), "secret") {
		t.Fatal("secret leak")
	}
}

func TestHTTPFailures(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(429)
		respond(w, `{"type":"/api/problems/rate_limit","status":429,"detail":"fixture-token"}`)
	})
	_, err := c.Recover(t.Context(), intent(c))
	var failure *HTTPError
	if !errors.As(err, &failure) || failure.Status != 429 || failure.RetryAfter != 5*time.Second || failure.Problem != "/api/problems/rate_limit" || strings.Contains(err.Error(), token) {
		t.Fatalf("failure %v %+v", err, failure)
	}
	if strings.Contains(fmt.Sprintf("%#v", c), token) {
		t.Fatal("credential leak")
	}
	if _, err := New(t.Context(), "other", token); err == nil {
		t.Fatal("invalid environment")
	}
	for _, env := range []Environment{Live, Testnet} {
		if _, err := New(t.Context(), env, ""); err == nil {
			t.Fatal("empty credential")
		}
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer target.Close()
	redirect := fixture(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) })
	if _, err := redirect.Recover(t.Context(), intent(redirect)); !errors.As(err, &failure) || failure.Status != 302 {
		t.Fatal(err)
	}
	for _, body := range []string{`bad`, strings.Repeat("a", maxResponse+1)} {
		bad := fixture(t, func(w http.ResponseWriter, r *http.Request) { respond(w, body) })
		if _, err := bad.Recover(t.Context(), intent(bad)); err == nil {
			t.Fatal("bad response accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Recover(ctx, intent(c)); !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("lost canceled cause: %v", err)
	}
}

func TestDefaultTransportCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/app-info" {
			respond(w, `{"id":"merchant"}`)
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := newClient(t.Context(), Testnet, token, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.Recover(ctx, intent(client))
		result <- err
	}()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("request never reached fixture")
	}
	if err := <-result; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("in-flight cancellation lost: %v", err)
	}
}

func TestRequestDiagnostics(t *testing.T) {
	c := &Client{token: token}
	cause := errors.New("connection refused")
	endpoint := "https://pay.api.testnet.xrocket.exchange/api/v1/invoice?clientInvoiceId=private-intent"
	reflected := fmt.Errorf("%w: %s with %s", cause, endpoint, token)
	native := &url.Error{Op: "Get", URL: endpoint, Err: reflected}
	for _, entry := range []struct {
		cause  error
		detail string
	}{
		{context.DeadlineExceeded, "context deadline exceeded"},
		{io.ErrUnexpectedEOF, "unexpected EOF"},
		{native, "connection refused"},
	} {
		err := c.failure("request", entry.cause)
		if !errors.Is(err, entry.cause) || !strings.Contains(err.Error(), entry.detail) {
			t.Fatalf("error lost cause: %v", err)
		}
		if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "private-intent") {
			t.Fatalf("error exposes request details: %v", err)
		}
	}
	err := c.failure("request", native)
	if !errors.Is(err, cause) || !errors.Is(err, native) {
		t.Fatal("native error chain lost")
	}
}

func TestMalformedProviderEvidence(t *testing.T) {
	for _, body := range []string{`{"id":"merchant"}{}`, `[]`, `null`, `{"id":"merchant","nested":[`, `{}`, `{"id":42}`, `{"id":"bad` + string([]byte{0xff}) + `"}`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { respond(w, body) }))
		c, err := newClient(t.Context(), Testnet, token, s.URL, s.Client().Transport)
		s.Close()
		if err == nil || c != nil {
			t.Fatalf("invalid merchant evidence accepted %s", body)
		}
		if strings.Contains(err.Error(), token) {
			t.Fatal("credential leak")
		}
	}
	for _, body := range []string{`{}`, `{"items":[]}`, `{"items":[],"pagination":{"next":123}}`, `{"items":null,"pagination":{"next":null}}`} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/invoice" {
				respond(w, invoiceJSON)
				return
			}
			respond(w, body)
		})
		i, err := c.Recover(t.Context(), intent(c))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Payments(t.Context(), i.Fact, nil, 100); err == nil {
			t.Fatalf("invalid payment page accepted %s", body)
		}
	}
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/invoice" {
			respond(w, invoiceJSON)
			return
		}
		w.WriteHeader(404)
		respond(w, `{"type":"/api/problems/invoice_not_found","status":404}`)
	})
	i, err := c.Recover(t.Context(), intent(c))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Payments(t.Context(), i.Fact, nil, 100); err == nil {
		t.Fatal("missing page rejection")
	}
	if _, err := c.CreateInvoice(t.Context(), intent(c), 0); err == nil {
		t.Fatal("missing create rejection")
	}
}
