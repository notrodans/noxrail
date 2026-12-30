# MTProto

Use the native gotd client for an application that needs Telegram MTProto access.
Bot API applications do not need this module.

## Client and session

Create a private session file and construct a client:

```go
storage, err := session.NewFile(".session/account.json")
if err != nil {
    return err
}

client, err := mtproto.New(appID, appHash, telegram.Options{
    SessionStorage: storage,
})
if err != nil {
    return err
}

return client.Run(ctx, func(ctx context.Context) error {
    user, err := client.Self(ctx)
    if err != nil {
        return err
    }
    fmt.Println(user.ID)
    return nil
})
```

Import `mtproto` and `session` from
`github.com/notrodans/noxrail/telegram/mtproto` and its `session` package.
Import `telegram` from `github.com/gotd/td/telegram`.
Supply Telegram application credentials and a cancellable context. The example
assumes a previously authorized session; use the login helpers below for the first login.

Use private directories on filesystems supporting atomic rename and directory sync
(e.g. Linux). Add `.session/` to the application's ignore rules. Session files contain
authorization credentials and must remain private. Use one application owner per
session path. For temporary sessions, use native gotd `session.StorageMemory`;
application-owned stores implement the native storage interface. Native `LogOut` removes
the stored session; closing the connection retains it.

## Login

Call a login helper explicitly inside `Run`, or after native `Start`.
Phone login requests the challenge and, if needed, the 2FA password through callbacks:

```go
user, err := auth.Phone(ctx, client, auth.PhoneOptions{
    Phone: phone,
    Code: askCode,
    Password: askPassword,
})
```

Import `auth` from `github.com/notrodans/noxrail/telegram/mtproto/auth`.
The callbacks have signatures `func(context.Context, *tg.AuthSentCode) (string, error)`
and `func(context.Context) (string, error)`. Use the returned native
`*tg.User` to verify the intended identity. A previously authorized client returns
its identity without asking again. The helper does not sign up new accounts.

For QR login, register the native update dispatcher before constructing the client:

```go
dispatcher := tg.NewUpdateDispatcher()
loggedIn := qrlogin.OnLoginToken(dispatcher)
// Set telegram.Options.UpdateHandler to dispatcher before constructing the client.
```

Then call inside the running client:

```go
user, err := auth.QR(ctx, client, loggedIn, auth.QROptions{
    Show: showToken,
    Password: askPassword,
})
```

Use `github.com/gotd/td/tg` for the dispatcher and
`github.com/gotd/td/telegram/auth/qrlogin` for the token type.
The presenter accepts `func(context.Context, qrlogin.Token) error`; present the token
privately to the account owner and respect its expiration. Do not log login tokens,
codes, passwords or session bytes.

## Lifecycle and errors

Use gotd's `Run` or `Start` / `Wait` / `Close` methods. With `Start`, use
`telegram.WithLifetime(ctx)` to tie the background connection to an application
context. Native options configure primary connection events and reconnection.

By default, observed loss of authorization stops the client and preserves the
original error in `*telegram.AuthLostError`. Check native provider errors with
`telegram.IsAuthLost` and `tgerr.Is`. Callers can override `OnAuthLost`.

Use `mtproto.FloodWait(err)` to inspect a positive flood-wait interval.
The operation owner decides how to wait or defer work; a network failure never
proves that an earlier RPC had no effect.
