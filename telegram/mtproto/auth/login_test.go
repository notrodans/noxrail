package auth

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	gotdauth "github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgmock"

	"github.com/notrodans/noxrail/telegram/mtproto"
)

func client(t *testing.T) (*telegram.Client, *tgmock.Mock) {
	t.Helper()
	mock := tgmock.NewRequire(t)
	c, err := mtproto.New(1, "hash", telegram.Options{
		SessionStorage: new(session.StorageMemory),
		Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc {
			return mock.Invoke
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, mock
}

func self(mock *tgmock.Mock, id int64) {
	mock.ExpectCall(&tg.UsersGetUsersRequest{ID: []tg.InputUserClass{&tg.InputUserSelf{}}}).
		ThenResult(&tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: id}}})
}

func TestExistingIdentity(t *testing.T) {
	c, mock := client(t)
	self(mock, 12)
	user, err := Phone(context.Background(), c, PhoneOptions{})
	if err != nil || user.ID != 12 {
		t.Fatalf("existing identity: %v %v", user, err)
	}
	self(mock, 12)
	user, err = QR(context.Background(), c, nil, QROptions{})
	if err != nil || user.ID != 12 {
		t.Fatalf("existing identity: %v %v", user, err)
	}
}

func TestPhoneLogin(t *testing.T) {
	c, mock := client(t)
	mock.Expect().ThenUnregistered()
	mock.ExpectCall(&tg.AuthSendCodeRequest{PhoneNumber: "+10000000000", APIID: 1, APIHash: "hash"}).
		ThenResult(&tg.AuthSentCode{Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "fixture"})
	mock.ExpectFunc(func(input bin.Encoder) {
		req, ok := input.(*tg.AuthSignInRequest)
		if !ok || req.PhoneNumber != "+10000000000" || req.PhoneCodeHash != "fixture" || req.PhoneCode != "12345" {
			t.Fatal("unexpected sign-in request")
		}
	}).ThenResult(&tg.AuthAuthorization{User: &tg.User{ID: 12}})
	self(mock, 12)
	user, err := Phone(context.Background(), c, PhoneOptions{
		Phone: "+10000000000",
		Code: func(_ context.Context, sent *tg.AuthSentCode) (string, error) {
			if sent.PhoneCodeHash != "fixture" {
				t.Fatal("native sent code lost")
			}
			return "12345", nil
		},
		Password: func(context.Context) (string, error) {
			t.Fatal("password requested without 2FA")
			return "", nil
		},
	})
	if err != nil || user.ID != 12 {
		t.Fatalf("phone login: %v %v", user, err)
	}
}

func TestPhonePasswordCallback(t *testing.T) {
	for _, password := range []func(context.Context) (string, error){
		nil,
		func(context.Context) (string, error) { return "", context.Canceled },
	} {
		c, mock := client(t)
		mock.Expect().ThenUnregistered()
		mock.Expect().ThenResult(&tg.AuthSentCode{Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "fixture"})
		mock.Expect().ThenRPCErr(tgerr.New(401, "SESSION_PASSWORD_NEEDED"))
		_, err := Phone(context.Background(), c, PhoneOptions{Phone: "+10000000000", Code: func(context.Context, *tg.AuthSentCode) (string, error) { return "12345", nil }, Password: password})
		want := gotdauth.ErrPasswordNotProvided
		if password != nil {
			want = context.Canceled
		}
		if !errors.Is(err, want) {
			t.Fatalf("password callback error: %v", err)
		}
	}
}

func TestQRLogin(t *testing.T) {
	c, mock := client(t)
	mock.Expect().ThenUnregistered()
	mock.ExpectCall(&tg.AuthExportLoginTokenRequest{APIID: 1, APIHash: "hash"}).
		ThenResult(&tg.AuthLoginToken{Token: []byte("fixture"), Expires: int(time.Now().Add(time.Minute).Unix())})
	mock.ExpectCall(&tg.AuthExportLoginTokenRequest{APIID: 1, APIHash: "hash"}).
		ThenResult(&tg.AuthLoginTokenSuccess{Authorization: &tg.AuthAuthorization{User: &tg.User{ID: 12}}})
	self(mock, 12)
	signal := make(chan struct{}, 1)
	user, err := QR(context.Background(), c, signal, QROptions{
		Show: func(_ context.Context, token qrlogin.Token) error {
			if token.Empty() {
				t.Fatal("empty token")
			}
			signal <- struct{}{}
			return nil
		},
	})
	if err != nil || user.ID != 12 {
		t.Fatalf("QR login: %v %v", user, err)
	}
}

func TestQRPasswordAndCancellation(t *testing.T) {
	cause := errors.New("password callback failed")
	c, mock := client(t)
	mock.Expect().ThenUnregistered()
	mock.Expect().ThenRPCErr(tgerr.New(401, "SESSION_PASSWORD_NEEDED"))
	_, err := QR(context.Background(), c, make(chan struct{}), QROptions{Show: func(context.Context, qrlogin.Token) error { return nil }, Password: func(context.Context) (string, error) { return "", cause }})
	if !errors.Is(err, cause) {
		t.Fatalf("password error: %v", err)
	}

	c, mock = client(t)
	mock.Expect().ThenUnregistered()
	mock.Expect().ThenResult(&tg.AuthLoginToken{Token: []byte("fixture"), Expires: int(time.Now().Add(time.Minute).Unix())})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = QR(ctx, c, make(chan struct{}), QROptions{Show: func(context.Context, qrlogin.Token) error { cancel(); return nil }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestLoginDoesNotHideErrors(t *testing.T) {
	for _, cause := range []error{tgerr.New(401, "SESSION_REVOKED"), tgerr.New(401, "USER_DEACTIVATED"), errors.New("network")} {
		c, mock := client(t)
		mock.Expect().ThenErr(cause)
		if _, err := Phone(context.Background(), c, PhoneOptions{}); !errors.Is(err, cause) {
			t.Fatalf("phone error: %v", err)
		}
		mock.Expect().ThenErr(cause)
		if _, err := QR(context.Background(), c, nil, QROptions{}); !errors.Is(err, cause) {
			t.Fatalf("QR error: %v", err)
		}
	}
	c, mock := client(t)
	mock.Expect().ThenUnregistered()
	if _, err := Phone(context.Background(), c, PhoneOptions{}); err == nil {
		t.Fatal("missing phone callbacks accepted")
	}
	mock.Expect().ThenUnregistered()
	if _, err := QR(context.Background(), c, nil, QROptions{}); err == nil {
		t.Fatal("missing QR callbacks accepted")
	}
}

func TestPasswordLogin(t *testing.T) {
	// Public Telegram SRP group and synthetic challenge from gotd's
	// crypto/srp/srp_test.go. The fixture accepts the native SRP proof.
	decode := func(value string) []byte {
		t.Helper()
		b, err := hex.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	algo := &tg.PasswordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow{
		Salt1: []byte("fixture-salt-one"),
		Salt2: []byte("fixture-salt-two"),
		G:     3,
		P: decode("C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F" +
			"48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C37" +
			"20FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F64" +
			"2477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4" +
			"A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754" +
			"FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4" +
			"E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F" +
			"0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B"),
	}
	challenge := decode("9C52401A6A8084EC82F01C3725D3FB448BD2F0C909F9D97726EAC4B7A74172D9" +
		"52F02466BE6734FA274D2B7429E27397F10372D66B400B80A5C5AE3F28B17BF3" +
		"105D7A2D2A885998CDC2DEFC208AEC217AB58859A9ABC2374AD93DC285F4B3FB" +
		"CAFF4143D7888F2425BD2FB711B25609CEB21757D935B1EF2F042173AD0CE2FE" +
		"0E474DAC53914BD25A8A9AED4AEA8953D55CB88621DB37B871EA0D04393AC098" +
		"7F68094CCC9DE8239251375D8FFFD263316CD528C097B7BC9FB919FBEDB76C52" +
		"5DF3413C374EE076D97A1E6D352BB7CC80FD13651B04B32E2E48C5268150842C" +
		"FD07CF855958B1B5EA9C36FDAD697FE3AEC8DCC6B1EFEC36874AF226204676CF")
	for _, mode := range []string{"phone", "qr"} {
		t.Run(mode, func(t *testing.T) {
			c, mock := client(t)
			mock.Expect().ThenUnregistered()
			if mode == "phone" {
				mock.Expect().ThenResult(&tg.AuthSentCode{Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "fixture"})
			}
			mock.Expect().ThenRPCErr(tgerr.New(401, "SESSION_PASSWORD_NEEDED"))
			pwd := &tg.AccountPassword{HasPassword: true, NewAlgo: algo, CurrentAlgo: algo,
				NewSecureAlgo: &tg.SecurePasswordKdfAlgoUnknown{}, SRPID: 7, SRPB: challenge}
			mock.ExpectCall(&tg.AccountGetPasswordRequest{}).ThenResult(pwd)
			mock.ExpectFunc(func(input bin.Encoder) {
				req, ok := input.(*tg.AuthCheckPasswordRequest)
				if !ok {
					t.Fatal("expected native password proof")
				}
				proof, ok := req.Password.(*tg.InputCheckPasswordSRP)
				if !ok || proof.SRPID != 7 || len(proof.A) == 0 || len(proof.M1) == 0 {
					t.Fatal("invalid native SRP proof")
				}
			}).ThenResult(&tg.AuthAuthorization{User: &tg.User{ID: 12}})
			self(mock, 12)
			asked := 0
			password := func(context.Context) (string, error) { asked++; return "synthetic-password", nil }
			var user *tg.User
			var err error
			if mode == "phone" {
				user, err = Phone(context.Background(), c, PhoneOptions{Phone: "+10000000000", Code: func(context.Context, *tg.AuthSentCode) (string, error) { return "12345", nil }, Password: password})
			} else {
				user, err = QR(context.Background(), c, make(chan struct{}), QROptions{Show: func(context.Context, qrlogin.Token) error { t.Fatal("unexpected QR presenter"); return nil }, Password: password})
			}
			if err != nil || user.ID != 12 || asked != 1 {
				t.Fatalf("2FA login: %v, callbacks: %d", err, asked)
			}
		})
	}
}

func TestPhoneDoesNotSignUp(t *testing.T) {
	c, mock := client(t)
	mock.Expect().ThenUnregistered()
	mock.Expect().ThenResult(&tg.AuthSentCode{Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "fixture"})
	mock.Expect().ThenResult(&tg.AuthAuthorizationSignUpRequired{})
	_, err := Phone(context.Background(), c, PhoneOptions{Phone: "+10000000000", Code: func(context.Context, *tg.AuthSentCode) (string, error) { return "12345", nil }})
	var signup *gotdauth.SignUpRequired
	if !errors.As(err, &signup) {
		t.Fatalf("unexpected signup result: %v", err)
	}
}
