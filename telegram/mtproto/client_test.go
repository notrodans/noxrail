package mtproto

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tgerr"
)

func TestNew(t *testing.T) {
	opts := telegram.Options{SessionStorage: new(session.StorageMemory)}
	for _, tt := range []struct {
		id      int
		hash    string
		options telegram.Options
	}{
		{0, "hash", opts},
		{1, " ", opts},
		{1, "hash", telegram.Options{}},
	} {
		if _, err := New(tt.id, tt.hash, tt.options); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	if client, err := New(1, "hash", opts); err != nil || client == nil {
		t.Fatalf("native client: %v", err)
	}
}

func TestStopOnAuthLost(t *testing.T) {
	cause := tgerr.New(401, "SESSION_REVOKED")
	if err := stopOnAuthLost(context.Background(), cause); !errors.Is(err, cause) {
		t.Fatal("original RPC error lost")
	}
}

func TestFloodWait(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want time.Duration
	}{
		{fmt.Errorf("wrapped: %w", tgerr.New(420, "FLOOD_WAIT_31")), 31 * time.Second},
		{tgerr.New(420, "FLOOD_PREMIUM_WAIT_2"), 2 * time.Second},
		{tgerr.New(420, "FLOOD_WAIT_0"), 0},
		{tgerr.New(400, "FLOOD_WAIT_1"), 0},
		{tgerr.New(420, "SLOWMODE_WAIT_2"), 0},
		{&tgerr.Error{Code: 420, Type: "FLOOD_WAIT", Argument: -1}, 0},
		{errors.New("network"), 0},
		{nil, 0},
	} {
		if got, ok := FloodWait(tt.err); got != tt.want || ok != (tt.want > 0) {
			t.Fatalf("FloodWait(%v) = %s, %t", tt.err, got, ok)
		}
	}
}

func TestFloodWaitOverflow(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("native integer cannot overflow a duration in seconds")
	}
	seconds := int64(time.Duration(1<<63-1)/time.Second) + 1
	err := &tgerr.Error{Code: 420, Type: tgerr.ErrFloodWait, Argument: int(seconds)}
	if wait, ok := FloodWait(err); wait != 0 || ok {
		t.Fatal("overflowing interval accepted")
	}
}
