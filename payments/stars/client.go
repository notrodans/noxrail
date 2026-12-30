// Package stars adapts authenticated one-time Telegram Stars invoice payments
// to the independent financial model. Commercial decisions belong to callers.
package stars

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/mymmrac/telego"
	payments "github.com/notrodans/noxrail/payments/core"
)

const (
	Currency   = "XTR"
	Provider   = "stars"
	Production = "production"
	Testnet    = "testnet"
)

// Client binds one authenticated native bot to a financial account. Use the
// same bot and environment for incoming updates, checkout and history.
type Client struct {
	bot     *telego.Bot
	account payments.Account
}

// New verifies the merchant with getMe. The caller configures and authenticates
// the transport, including the test-server path if environment is Testnet;
// getMe cannot establish the environment itself.
func New(ctx context.Context, bot *telego.Bot, environment string) (*Client, error) {
	if bot == nil || (environment != Production && environment != Testnet) {
		return nil, errors.New("invalid Stars bot configuration")
	}
	me, err := bot.GetMe(ctx)
	if err != nil {
		return nil, fmt.Errorf("verify Stars merchant: %w", err)
	}
	if me == nil || !me.IsBot || !validUserID(me.ID) {
		return nil, errors.New("invalid Stars merchant identity")
	}
	return &Client{bot: bot, account: payments.Account{
		Provider: Provider, Environment: environment, Merchant: strconv.FormatInt(me.ID, 10),
	}}, nil
}

// Account returns the verified merchant and caller-configured environment.
func (c *Client) Account() payments.Account { return c.account }

func validUserID(id int64) bool { return id > 0 && id < 1<<52 }

func payerID(payer string) (int64, bool) {
	id, err := strconv.ParseInt(payer, 10, 64)
	return id, err == nil && validUserID(id) && strconv.FormatInt(id, 10) == payer
}

func userPayer(user *telego.User) string {
	if user == nil || user.IsBot || !validUserID(user.ID) {
		return ""
	}
	return strconv.FormatInt(user.ID, 10)
}

func integerStars(amount payments.Amount) (int, error) {
	if amount.Currency != Currency {
		return 0, errors.New("payment currency must be XTR")
	}
	n, err := strconv.Atoi(amount.Value)
	if err != nil {
		return 0, fmt.Errorf("amount must fit a whole Stars Bot API integer: %w", err)
	}
	return n, nil
}

func (c *Client) intentAmount(intent payments.Intent) (int, error) {
	if err := intent.Validate(); err != nil {
		return 0, err
	}
	if intent.Account != c.account {
		return 0, errors.New("intent belongs to a different merchant or environment")
	}
	if intent.Payer != "" {
		if _, ok := payerID(intent.Payer); !ok {
			return 0, errors.New("invalid Stars payer identity")
		}
	}
	return integerStars(intent.Quote)
}
