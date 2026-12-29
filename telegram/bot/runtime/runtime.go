// Package runtime provides an explicit single-bot process lifecycle.
package runtime

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/ingress"
	"github.com/notrodans/noxrail/telegram/bot/ingress/polling"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
)

// Mode selects the ingress used by this process.
type Mode string

const (
	Polling Mode = "polling"
	Webhook Mode = "webhook"
)

// Options configures the selected transport and HTTP lifecycle.
type Options struct {
	Mode         Mode
	Polling      polling.Options
	Webhook      webhook.Options
	Listen, Path string
	// ShutdownTimeout bounds draining after cancellation; zero uses ten seconds.
	ShutdownTimeout time.Duration
	// Readiness is an optional local readiness indicator for this runtime.
	Readiness *Readiness
}

// Run binds one ingress to a configured native router. Webhook mode serves HTTP
// behind an HTTPS endpoint configured independently by the application operator.
// Cancellation stops admission and gives active handlers a shutdown budget.
// Run waits for admitted handlers to return after cancellation; handlers
// must honor context cancellation. Resources remain owned by the application.
func Run(ctx context.Context, bot *telego.Bot, root *telegohandler.HandlerGroup, opts Options) error {
	if bot == nil || root == nil {
		return errors.New("bot runtime: bot and router required")
	}
	if opts.ShutdownTimeout == 0 {
		opts.ShutdownTimeout = 10 * time.Second
	}
	if opts.ShutdownTimeout < 0 {
		return errors.New("bot runtime: invalid shutdown timeout")
	}
	dispatch := ingress.Native(bot, root)
	switch opts.Mode {
	case Polling:
		finish, err := opts.Readiness.begin(ctx)
		if err != nil {
			return err
		}
		defer finish()
		return runPolling(ctx, bot, dispatch, opts.Polling, opts.ShutdownTimeout)
	case Webhook:
		if opts.Listen == "" {
			opts.Listen = "127.0.0.1:8080"
		}
		if opts.Path == "" {
			opts.Path = "/telegram"
		}
		parsed, pathErr := url.ParseRequestURI(opts.Path)
		if pathErr != nil || !strings.HasPrefix(opts.Path, "/") || parsed.Path != opts.Path || parsed.RawQuery != "" {
			return errors.New("bot runtime: invalid webhook path")
		}
		h, err := webhook.New(dispatch, opts.Webhook)
		if err != nil {
			return err
		}
		var inFlight sync.RWMutex
		handler := webhookAdmission(ctx, opts.Path, h, &inFlight)
		srv := &http.Server{Addr: opts.Listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
		var listenConfig net.ListenConfig
		listener, err := listenConfig.Listen(ctx, "tcp", opts.Listen)
		if err != nil {
			return err
		}
		finish, err := opts.Readiness.begin(ctx)
		if err != nil {
			_ = listener.Close()
			return err
		}
		defer finish()
		done := make(chan error, 1)
		go func() { done <- srv.Serve(listener) }()
		select {
		case err := <-done:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), opts.ShutdownTimeout)
			defer cancel()
			err = srv.Shutdown(stop)
			if err != nil {
				closeErr := srv.Close()
				// Close cancels request contexts but does not wait for handlers.
				// Do not return while an admitted handler still owns app resources.
				inFlight.Lock()
				defer inFlight.Unlock()
				return errors.Join(err, closeErr)
			}
			err = <-done
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		}
	default:
		return errors.New("bot runtime: choose polling or webhook")
	}
}

// Admission stops before dispatch, while the lock tracks admitted HTTP requests.
func webhookAdmission(ctx context.Context, path string, h http.Handler, inFlight *sync.RWMutex) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		inFlight.RLock()
		defer inFlight.RUnlock()
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Keep fetch and admission tied to the stop signal, but let an already admitted
// handler finish with the original context values until the drain budget expires.
func runPolling(ctx context.Context, client polling.Client, dispatch ingress.Dispatch, opts polling.Options, timeout time.Duration) error {
	work, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-work.Done():
		case <-timer.C:
			cancel(context.DeadlineExceeded)
		}
	})
	defer func() {
		stop()
		cancel(nil)
	}()

	var drainErr error
	err := polling.Run(ctx, client, func(_ context.Context, update telego.Update) error {
		// DispatchBatch checks cancellation immediately before admission.
		err := dispatch(work, update)
		if ctx.Err() != nil {
			drainErr = err
		}
		return err
	}, opts)
	if errors.Is(context.Cause(work), context.DeadlineExceeded) {
		return errors.Join(context.DeadlineExceeded, drainErr)
	}
	if drainErr != nil {
		return drainErr
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return err
}
