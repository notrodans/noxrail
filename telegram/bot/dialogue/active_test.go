package dialogue_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/memory"
)

func TestActiveSession(t *testing.T) {
	ctx := t.Context()
	e, err := dialogue.New[leadStep, leadData](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "draft"}
	if _, ok, err := e.LoadActive(ctx, key); err != nil || ok {
		t.Fatal(ok, err)
	}
	s, ok, err := e.StartActive(ctx, key, "name", leadData{})
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	if _, ok, err := e.StartActive(ctx, key, "name", leadData{}); err != nil || ok {
		t.Fatal(ok, err)
	}
	other, ok, err := e.LoadActive(ctx, key)
	if err != nil || !ok {
		t.Fatal(other, ok, err)
	}
	next, ok, err := s.Transition(ctx, "confirm", leadData{Name: "Alice"})
	if err != nil || !ok || next.Step != "confirm" || next.Data.Name != "Alice" || next.Revision.Version != 2 {
		t.Fatal(next, ok, err)
	}
	// Neither copying a handle nor editing its public snapshot can upgrade its
	// optimistic concurrency token. No read-before-write retry is allowed.
	other.Revision = next.Revision
	if _, ok, err := other.Transition(ctx, "confirm", leadData{Name: "Bob"}); err != nil || ok {
		t.Fatal(ok, err)
	}
	if ok, err := other.Finish(ctx); err != nil || ok {
		t.Fatal(ok, err)
	}
	if now, ok, err := e.Load(ctx, key); err != nil || !ok || now.Data.Name != "Alice" {
		t.Fatal(now, ok, err)
	}
	reopened, ok, err := e.LoadActive(ctx, key)
	if err != nil || !ok {
		t.Fatal(reopened, ok, err)
	}
	third, ok, err := reopened.Transition(ctx, "done", leadData{Name: "Alice"})
	if err != nil || !ok || third.Revision.Version != 3 {
		t.Fatal(third, ok, err)
	}
	raw, err := json.Marshal(third)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(third.Session)
	if err != nil || string(want) != string(raw) {
		t.Fatalf("runtime state leaked into serialized snapshot: %s", raw)
	}
	if ok, err := third.Finish(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, ok, err := e.LoadActive(ctx, key); err != nil || ok {
		t.Fatal(ok, err)
	}
}

func TestActiveSessionConcurrentTransitions(t *testing.T) {
	e, err := dialogue.New[leadStep, leadData](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "draft"}
	s, ok, err := e.StartActive(t.Context(), key, "name", leadData{})
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, ok, err := s.Transition(t.Context(), "confirm", leadData{Name: "Alice"})
			if err != nil {
				t.Error(err)
			}
			if ok {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal(wins.Load())
	}
}

func TestActiveSessionCannotRemoveRecreatedSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, err := dialogue.New[leadStep, leadData](memory.New(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "draft"}
		s, ok, err := e.StartActive(t.Context(), key, "name", leadData{})
		if err != nil || !ok {
			t.Fatal(s, ok, err)
		}
		time.Sleep(time.Second)
		fresh, ok, err := e.StartActive(t.Context(), key, "name", leadData{})
		if err != nil || !ok || fresh.Revision.Session == s.Revision.Session {
			t.Fatal(fresh, ok, err)
		}
		if ok, err := s.Finish(t.Context()); err != nil || ok {
			t.Fatal(ok, err)
		}
		if _, ok, err := s.Transition(t.Context(), "confirm", leadData{}); err != nil || ok {
			t.Fatal(ok, err)
		}
	})
}

type failedStore struct {
	dialogue.Store
	failure error
	calls   int
}

func (s *failedStore) CompareAndSwap(context.Context, dialogue.Key, dialogue.Revision, *dialogue.Record, time.Time) (bool, error) {
	s.calls++
	return false, s.failure
}

func TestActiveSessionPreservesStoreError(t *testing.T) {
	failure := errors.New("store transaction failed")
	store := &failedStore{Store: memory.New(), failure: failure}
	e, err := dialogue.New[leadStep, leadData](store, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "draft"}
	s, ok, err := e.StartActive(t.Context(), key, "name", leadData{})
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	if _, ok, err := s.Transition(t.Context(), "confirm", leadData{}); !errors.Is(err, failure) || ok || store.calls != 1 {
		t.Fatal(ok, err, store.calls)
	}
	if ok, err := s.Finish(t.Context()); !errors.Is(err, failure) || ok || store.calls != 2 {
		t.Fatal(ok, err, store.calls)
	}
	var unbound dialogue.ActiveSession[leadStep, leadData]
	if _, ok, err := unbound.Transition(t.Context(), "confirm", leadData{}); err == nil || ok {
		t.Fatal(ok, err)
	}
	if ok, err := unbound.Finish(t.Context()); err == nil || ok {
		t.Fatal(ok, err)
	}
}
