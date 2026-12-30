package mtproto_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	gotdsession "github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"

	"github.com/notrodans/noxrail/telegram/mtproto"
	filesession "github.com/notrodans/noxrail/telegram/mtproto/session"
)

func TestNativeLifecycle(t *testing.T) {
	const dc = 2
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	testCluster := cluster.NewCluster(cluster.Options{})
	server, dispatcher := testCluster.DC(dc, "local")
	var revoked atomic.Bool
	sessions := make(chan tgtest.Session, 8)
	dispatcher.Result(tg.AuthLogOutRequestTypeID, &tg.AuthLoggedOut{})
	dispatcher.HandleFunc(tg.UsersGetUsersRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		if revoked.Load() {
			return server.SendErr(req, tgerr.New(401, "SESSION_REVOKED"))
		}
		sessions <- req.Session
		return server.SendVector(req, &tg.User{ID: 42})
	})
	done := make(chan error, 1)
	go func() { done <- testCluster.Up(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("local server: %v", err)
		}
	})
	select {
	case <-testCluster.Ready():
	case <-ctx.Done():
		t.Fatal("server startup timeout")
	}

	path := filepath.Join(t.TempDir(), "private", "account")
	store, err := filesession.NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 8)
	options := telegram.Options{
		PublicKeys:     testCluster.Keys(),
		Resolver:       testCluster.Resolver(),
		DCList:         testCluster.List(),
		DC:             dc,
		NoUpdates:      true,
		SessionStorage: store,
		OnConnectionStateEvent: func(event telegram.ConnectionStateEvent) {
			if event.State == telegram.ConnectionStateReady {
				select {
				case ready <- struct{}{}:
				default:
				}
			}
		},
	}
	client, err := mtproto.New(1, "fixture", options)
	if err != nil {
		t.Fatal(err)
	}
	lifetime, stop := context.WithCancel(ctx)
	defer stop()
	if err := client.Start(ctx, telegram.WithLifetime(lifetime)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	waitReady := func() {
		t.Helper()
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("client readiness timeout")
		}
	}
	waitReady()
	if user, err := client.Self(ctx); err != nil || user.ID != 42 {
		t.Fatalf("self: %v %v", user, err)
	}
	first := <-sessions
	// A real loopback connection is dropped; the SDK must reconnect and
	// continue using the same authorization without application retries.
	server.ForceDisconnect(first)
	waitReady()
	if user, err := client.Self(ctx); err != nil || user.ID != 42 {
		t.Fatalf("self after reconnect: %v %v", user, err)
	}
	second := <-sessions
	if first.AuthKey != second.AuthKey {
		t.Fatal("reconnect replaced authorization key")
	}
	stop()
	if err := client.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}

	// A fresh client loads the persisted key. Compare the actual stored
	// authorization keys without printing them.
	loaded, err := (&gotdsession.Loader{Storage: store}).Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := filesession.NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	options.SessionStorage = reopened
	restarted, err := mtproto.New(1, "fixture", options)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Start(ctx, telegram.WithLifetime(ctx)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Close() })
	waitReady()
	if user, err := restarted.Self(ctx); err != nil || user.ID != 42 {
		t.Fatalf("restored self: %v %v", user, err)
	}
	<-sessions
	persisted, err := (&gotdsession.Loader{Storage: reopened}).Load(ctx)
	if err != nil || !bytes.Equal(loaded.AuthKey, persisted.AuthKey) {
		t.Fatal("restart did not retain authorization")
	}

	// Confirmed revocation triggers the native AuthLostError. The original
	// Telegram error survives the lifecycle shutdown.
	revoked.Store(true)
	if _, err := restarted.Self(ctx); !tgerr.Is(err, "SESSION_REVOKED") {
		t.Fatalf("RPC revocation: %v", err)
	}
	var lost *telegram.AuthLostError
	err = restarted.Wait(ctx)
	if !errors.As(err, &lost) || !tgerr.Is(lost.Err, "SESSION_REVOKED") {
		t.Fatalf("client revocation: %v", err)
	}

	// Native LogOut uses StoreSession(nil), which must remove the credential
	// rather than leave an empty or still-authorized file.
	revoked.Store(false)
	last, err := mtproto.New(1, "fixture", options)
	if err != nil {
		t.Fatal(err)
	}
	if err := last.Start(ctx, telegram.WithLifetime(ctx)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = last.Close() })
	if _, err := last.LogOut(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.LoadSession(ctx); !errors.Is(err, gotdsession.ErrNotFound) {
		t.Fatalf("logout did not clear stored session: %v", err)
	}
	if err := last.Close(); err != nil {
		t.Fatal(err)
	}
}
