// Package auth provides explicit, sequential login helpers for existing
// Telegram accounts. It does not own credentials or a client lifecycle.
package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/gotd/td/telegram"
	gotdauth "github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// PhoneOptions provides a phone number and interactive callbacks. Password is
// requested only when Telegram requires two-factor authentication.
type PhoneOptions struct {
	Phone    string
	Code     gotdauth.CodeAuthenticatorFunc
	Password func(context.Context) (string, error)
	SendCode gotdauth.SendCodeOptions
}

// Phone returns the existing authorized identity or completes a phone login.
// Invoke it inside the client's Run callback or after Start. The caller must
// verify the returned identity before accepting it as a particular account.
// A failure is returned without retrying or creating a new Telegram account.
func Phone(ctx context.Context, client *telegram.Client, options PhoneOptions) (*tg.User, error) {
	user, err := currentUser(ctx, client)
	if err != nil || user != nil {
		return user, err
	}
	if strings.TrimSpace(options.Phone) == "" || options.Code == nil {
		return nil, errors.New("phone number and code callback are required")
	}
	flow := gotdauth.NewFlow(phoneAuthenticator{
		UserAuthenticator: gotdauth.CodeOnly(options.Phone, options.Code),
		password:          options.Password,
	}, options.SendCode)
	if err := flow.Run(ctx, client.Auth()); err != nil {
		return nil, err
	}
	return client.Self(ctx)
}

type phoneAuthenticator struct {
	gotdauth.UserAuthenticator
	password func(context.Context) (string, error)
}

func (a phoneAuthenticator) Password(ctx context.Context) (string, error) {
	if a.password == nil {
		return "", gotdauth.ErrPasswordNotProvided
	}
	return a.password(ctx)
}

// QROptions contains the application-provided token presenter and optional
// 2FA callback. Show may be called again when Telegram refreshes the token.
type QROptions struct {
	Show     func(context.Context, qrlogin.Token) error
	Password func(context.Context) (string, error)
}

// QR returns the existing authorized identity or logs in using a QR token.
// Register qrlogin.OnLoginToken with the client's native update dispatcher
// before starting the client and pass its signal as loggedIn. The caller
// supplies the presenter and validates the resulting Telegram identity.
func QR(ctx context.Context, client *telegram.Client, loggedIn qrlogin.LoggedIn, options QROptions) (*tg.User, error) {
	user, err := currentUser(ctx, client)
	if err != nil || user != nil {
		return user, err
	}
	if loggedIn == nil || options.Show == nil {
		return nil, errors.New("login token signal and QR presenter are required")
	}
	_, err = client.QR().Auth(ctx, loggedIn, options.Show)
	if tgerr.Is(err, "SESSION_PASSWORD_NEEDED") && options.Password != nil {
		password, passwordErr := options.Password(ctx)
		if passwordErr != nil {
			return nil, passwordErr
		}
		_, err = client.Auth().Password(ctx, password)
	}
	if err != nil {
		return nil, err
	}
	return client.Self(ctx)
}

// Only the protocol's unregistered-key response admits a new login.
// Other 401 responses, transport failures and revocations retain their cause.
func currentUser(ctx context.Context, client *telegram.Client) (*tg.User, error) {
	user, err := client.Self(ctx)
	if rpc, ok := tgerr.As(err); ok && rpc.IsCode(401) && rpc.IsType("AUTH_KEY_UNREGISTERED") {
		return nil, nil
	}
	return user, err
}
