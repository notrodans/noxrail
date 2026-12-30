package polling

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
)

type fakeClient struct{ requests []int }

func (f *fakeClient) GetUpdates(_ context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
	f.requests = append(f.requests, p.Offset)
	var batch []telego.Update
	for _, id := range []int{201, 202, 203} {
		if id >= p.Offset {
			batch = append(batch, telego.Update{UpdateID: id})
		}
	}
	return batch, nil
}

func TestFailedUpdateDoesNotConfirmLaterBatch(t *testing.T) {
	f := &fakeClient{}
	fail := errors.New("db abort")
	var seen []int
	first := true
	dispatch := func(_ context.Context, u telego.Update) error {
		seen = append(seen, u.UpdateID)
		if u.UpdateID == 202 && first {
			first = false
			return fail
		}
		return nil
	}
	next, id, err := pollOnce(t.Context(), f, dispatch, telego.GetUpdatesParams{}, 0)
	if next != 202 || id != 202 || !errors.Is(err, fail) {
		t.Fatalf("next=%d id=%d err=%v", next, id, err)
	}
	next, id, err = pollOnce(t.Context(), f, dispatch, telego.GetUpdatesParams{}, next)
	if next != 204 || id != 0 || err != nil {
		t.Fatalf("next=%d id=%d err=%v", next, id, err)
	}
	next, id, err = pollOnce(t.Context(), f, dispatch, telego.GetUpdatesParams{}, next)
	if next != 204 || id != 0 || err != nil {
		t.Fatal(next, id, err)
	}
	if !reflect.DeepEqual(f.requests, []int{0, 202, 204}) || !reflect.DeepEqual(seen, []int{201, 202, 202, 203}) {
		t.Fatalf("requests=%v seen=%v", f.requests, seen)
	}
}

func TestRunCancelsBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := &fakeClient{}
	err := Run(ctx, f, func(context.Context, telego.Update) error { return errors.New("injected") }, Options{InitialBackoff: time.Hour, MaxBackoff: time.Hour, OnError: func(context.Context, int, error) { cancel() }})
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(f.requests, []int{0}) {
		t.Fatalf("err=%v requests=%v", err, f.requests)
	}
}

type deadlineClient struct{ t *testing.T }

func (c deadlineClient) GetUpdates(ctx context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) <= time.Duration(p.Timeout)*time.Second {
		c.t.Error("HTTP request needs a deadline beyond the Telegram long-poll timeout")
	}
	return nil, nil
}
func TestGetUpdatesHasDeadline(t *testing.T) {
	_, _, err := pollOnce(context.Background(), deadlineClient{t}, func(context.Context, telego.Update) error { return nil }, telego.GetUpdatesParams{Timeout: 2}, 0)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCancelInFlightLongPoll(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bot, err := telego.NewBot("123456:"+strings.Repeat("x", 35), telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, bot, func(context.Context, telego.Update) error { return nil }, Options{TimeoutSeconds: 30})
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("poll request did not reach local HTTP API")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long poll did not cancel promptly")
	}
}

func TestDispatchBatchApplicationOwnedLoop(t *testing.T) {
	failure := errors.New("application admission failed")
	page := []telego.Update{{UpdateID: 3}, {UpdateID: 1}, {UpdateID: 2}}
	var seen []int
	next, id, err := DispatchBatch(t.Context(), func(_ context.Context, u telego.Update) error {
		seen = append(seen, u.UpdateID)
		if u.UpdateID == 2 {
			return failure
		}
		return nil
	}, page, 0)
	if next != 2 || id != 2 || !errors.Is(err, failure) || !reflect.DeepEqual(seen, []int{1, 2}) {
		t.Fatalf("next=%d failed=%d err=%v seen=%v", next, id, err, seen)
	}
	if page[0].UpdateID != 3 {
		t.Fatal("caller page mutated")
	}
}

func TestDispatchBatchRejectsUnrepresentableOffset(t *testing.T) {
	next, _, err := DispatchBatch(t.Context(), func(context.Context, telego.Update) error {
		t.Fatal("an update without a representable acknowledgement must not dispatch")
		return nil
	}, []telego.Update{{UpdateID: math.MaxInt}}, 42)
	if err == nil || next != 42 {
		t.Fatal(next, err)
	}
}

func TestRunRejectsInvalidStartupOptions(t *testing.T) {
	client := clientFunc(func(context.Context, *telego.GetUpdatesParams) ([]telego.Update, error) {
		t.Fatal("invalid startup configuration reached Telegram")
		return nil, nil
	})
	for _, opts := range []Options{{Limit: -1}, {Limit: 101}, {InitialOffset: -1}, {InitialBackoff: -time.Second}, {MaxBackoff: -time.Second}} {
		if err := Run(t.Context(), client, func(context.Context, telego.Update) error { return nil }, opts); err == nil {
			t.Fatal(opts)
		}
	}
}

type clientFunc func(context.Context, *telego.GetUpdatesParams) ([]telego.Update, error)

func (f clientFunc) GetUpdates(ctx context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
	return f(ctx, p)
}

func rateLimit(seconds int) error {
	return fmt.Errorf("wrapped: %w", &telegoapi.Error{ErrorCode: http.StatusTooManyRequests, Parameters: &telegoapi.ResponseParameters{RetryAfter: seconds}})
}

func TestRunHonorsRetryAfterWithoutAcknowledgingFailedUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := time.Now()
		var offsets, seen []int
		var elapsed []time.Duration
		f := clientFunc(func(_ context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
			offsets = append(offsets, p.Offset)
			elapsed = append(elapsed, time.Since(started))
			switch len(offsets) {
			case 1:
				return nil, rateLimit(3)
			case 2:
				return []telego.Update{{UpdateID: 201}, {UpdateID: 202}, {UpdateID: 203}}, nil
			case 3:
				return []telego.Update{{UpdateID: 202}, {UpdateID: 203}}, nil
			default:
				cancel()
				return nil, nil
			}
		})
		first := true
		dispatch := func(_ context.Context, u telego.Update) error {
			seen = append(seen, u.UpdateID)
			if u.UpdateID == 202 && first {
				first = false
				return rateLimit(5)
			}
			return nil
		}
		err := Run(ctx, f, dispatch, Options{InitialBackoff: 10 * time.Millisecond, MaxBackoff: 20 * time.Millisecond})
		if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(offsets, []int{0, 0, 202, 204}) || !reflect.DeepEqual(seen, []int{201, 202, 202, 203}) {
			t.Fatalf("offsets=%v seen=%v err=%v", offsets, seen, err)
		}
		want := []time.Duration{0, 3 * time.Second, 8 * time.Second, 8 * time.Second}
		if !reflect.DeepEqual(elapsed, want) {
			t.Fatalf("elapsed=%v want=%v", elapsed, want)
		}
	})
}

func TestRunLocalBackoffIsStillMinimum(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		calls := 0
		f := clientFunc(func(_ context.Context, _ *telego.GetUpdatesParams) ([]telego.Update, error) {
			calls++
			if calls == 1 {
				return nil, rateLimit(1)
			}
			if time.Since(start) != 2*time.Second {
				t.Errorf("retry after %s", time.Since(start))
			}
			cancel()
			return nil, nil
		})
		if err := Run(ctx, f, func(context.Context, telego.Update) error { return nil }, Options{InitialBackoff: 2 * time.Second, MaxBackoff: 2 * time.Second}); !errors.Is(err, context.Canceled) || calls != 2 {
			t.Fatal(err, calls)
		}
	})
}

func TestRunCancelsProviderDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		calls := 0
		f := clientFunc(func(_ context.Context, _ *telego.GetUpdatesParams) ([]telego.Update, error) {
			calls++
			return nil, rateLimit(60)
		})
		if err := Run(ctx, f, func(context.Context, telego.Update) error { return nil }, Options{}); !errors.Is(err, context.DeadlineExceeded) || calls != 1 || time.Since(start) != 2*time.Second {
			t.Fatalf("err=%v calls=%d elapsed=%s", err, calls, time.Since(start))
		}
	})
}

func TestFetchPreservesNativeParamsAndDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, timeout := range []int{0, 2, 30} {
			params := telego.GetUpdatesParams{
				Offset: 42, Timeout: timeout, Limit: 50,
				AllowedUpdates: []string{"message", "callback_query"},
			}
			want := []telego.Update{{UpdateID: 42}, {UpdateID: 43}}
			calls := 0
			got, err := Fetch(t.Context(), clientFunc(func(ctx context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
				calls++
				if !reflect.DeepEqual(*p, params) {
					t.Fatalf("params=%+v want=%+v", *p, params)
				}
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) != time.Duration(timeout)*time.Second+10*time.Second {
					t.Fatalf("deadline=%v ok=%v", deadline, ok)
				}
				return want, nil
			}), params)
			if err != nil || calls != 1 || !reflect.DeepEqual(got, want) {
				t.Fatalf("page=%v calls=%d err=%v", got, calls, err)
			}
		}
	})
}

func TestFetchRespectsEarlierDeadlineWithoutRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		calls := 0
		page, err := Fetch(ctx, clientFunc(func(ctx context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
			calls++
			if p.Offset != 7 {
				t.Fatal(p.Offset)
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}), telego.GetUpdatesParams{Offset: 7, Timeout: 30})
		if page != nil || calls != 1 || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(page, calls, err)
		}
	})
}

func TestFetchReturnsClientErrorUnchanged(t *testing.T) {
	failure := rateLimit(60)
	calls := 0
	batch, err := Fetch(t.Context(), clientFunc(func(_ context.Context, _ *telego.GetUpdatesParams) ([]telego.Update, error) {
		calls++
		return nil, failure
	}), telego.GetUpdatesParams{})
	//nolint:errorlint // The client error must be returned without wrapping.
	if batch != nil || calls != 1 || err != failure {
		t.Fatal(batch, calls, err)
	}
}

func TestFetchDelegatesProviderLimit(t *testing.T) {
	for _, limit := range []int{-1, 101} {
		failure := &telegoapi.Error{ErrorCode: http.StatusBadRequest}
		calls := 0
		_, err := Fetch(t.Context(), clientFunc(func(_ context.Context, p *telego.GetUpdatesParams) ([]telego.Update, error) {
			calls++
			if p.Limit != limit {
				t.Fatal(p.Limit)
			}
			return nil, failure
		}), telego.GetUpdatesParams{Limit: limit})
		if !errors.Is(err, failure) || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}

func TestFetchRejectsInvalidParamsBeforeRequest(t *testing.T) {
	client := clientFunc(func(context.Context, *telego.GetUpdatesParams) ([]telego.Update, error) {
		t.Fatal("invalid fetch reached client")
		return nil, nil
	})
	params := []telego.GetUpdatesParams{
		{Offset: -1}, {Timeout: -1},
	}
	if int64(math.MaxInt) > maxTimeoutSeconds {
		params = append(params, telego.GetUpdatesParams{Timeout: math.MaxInt})
	}
	for _, p := range params {
		if _, err := Fetch(t.Context(), client, p); err == nil {
			t.Fatalf("accepted %+v", p)
		}
	}
	if _, err := Fetch(t.Context(), nil, telego.GetUpdatesParams{}); err == nil {
		t.Fatal("accepted nil client")
	}
}
