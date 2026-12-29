package album_test

import (
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/album"
)

func message(chat int64, group string, id int) telego.Message {
	return telego.Message{
		Chat: telego.Chat{ID: chat}, MediaGroupID: group, MessageID: id,
		Photo: []telego.PhotoSize{{FileID: "fixture"}},
	}
}

func newBuffer(t *testing.T, options album.Options) *album.Buffer {
	t.Helper()
	b, err := album.New(options)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBufferDeduplicatesAndFlushesInOrder(t *testing.T) {
	start := time.Unix(100, 0)
	b := newBuffer(t, album.Options{MaxGroups: 3, Quiet: time.Second, MaxAge: 3 * time.Second})
	for _, m := range []telego.Message{message(2, "z", 3), message(1, "a", 9), message(2, "z", 1)} {
		if added, err := b.Add(start, m); !added || err != nil {
			t.Fatal(added, err)
		}
	}
	if added, err := b.Add(start.Add(900*time.Millisecond), message(2, "z", 3)); added || err != nil {
		t.Fatal(added, err)
	}
	if got := b.FlushDue(start.Add(999 * time.Millisecond)); len(got) != 0 {
		t.Fatal(got)
	}
	groups := b.FlushDue(start.Add(time.Second))
	if len(groups) != 2 || groups[0].Key.ChatID != 1 || groups[1].Key.ChatID != 2 || len(groups[1].Messages) != 2 || groups[1].Messages[0].MessageID != 1 || groups[1].Messages[1].MessageID != 3 {
		t.Fatal(groups)
	}
	if got := b.FlushAll(); len(got) != 0 {
		t.Fatal(got)
	}
	if added, err := b.Add(start.Add(time.Second), message(2, "z", 3)); !added || err != nil {
		t.Fatal("late arrival should be application-owned", added, err)
	}
}

func TestBufferCapacityAndExpiry(t *testing.T) {
	start := time.Unix(100, 0)
	b := newBuffer(t, album.Options{MaxGroups: 1, Quiet: time.Second, MaxAge: 2 * time.Second})
	for i, offset := range []time.Duration{0, 900 * time.Millisecond, 1800 * time.Millisecond} {
		if added, err := b.Add(start.Add(offset), message(2, "z", i+1)); !added || err != nil {
			t.Fatal(added, err)
		}
	}
	if added, err := b.Add(start.Add(1850*time.Millisecond), message(2, "other", 1)); added || err == nil {
		t.Fatal("capacity: ", added, err)
	}
	if added, err := b.Add(start.Add(2*time.Second), message(2, "z", 4)); added || err == nil {
		t.Fatal("expired: ", added, err)
	}
	groups := b.FlushDue(start.Add(2 * time.Second))
	if len(groups) != 1 || len(groups[0].Messages) != 3 {
		t.Fatal(groups)
	}
	for i := 1; i <= 10; i++ {
		if added, err := b.Add(start, message(2, "z", i)); !added || err != nil {
			t.Fatal(i, added, err)
		}
	}
	if added, err := b.Add(start, message(2, "z", 11)); added || err == nil {
		t.Fatal("oversize group accepted", added, err)
	}
	key, _ := album.KeyOf(message(2, "z", 1))
	group, ok := b.Flush(key)
	if !ok || len(group.Messages) != 10 {
		t.Fatal(ok, group)
	}
	if _, ok = b.Flush(key); ok {
		t.Fatal("flushed twice")
	}
}

func TestBufferKeyScopeAndConcurrentDuplicate(t *testing.T) {
	b := newBuffer(t, album.Options{MaxGroups: 3, Quiet: time.Second, MaxAge: time.Second})
	start := time.Unix(100, 0)
	normal, business, guest := message(4, "same", 1), message(4, "same", 1), message(4, "same", 1)
	business.BusinessConnectionID = "business"
	guest.GuestQueryID = "guest"
	var wg sync.WaitGroup
	var count atomic.Int32
	for _, m := range []telego.Message{normal, business, guest} {
		for range 8 {
			wg.Go(func() {
				added, err := b.Add(start, m)
				if err != nil {
					t.Error(err)
				}
				if added {
					count.Add(1)
				}
			})
		}
	}
	wg.Wait()
	groups := b.FlushAll()
	var keys []album.Key
	for _, group := range groups {
		keys = append(keys, group.Key)
	}
	want := []album.Key{
		{ChatID: 4, MediaGroupID: "same"},
		{ChatID: 4, MediaGroupID: "same", GuestQueryID: "guest"},
		{ChatID: 4, MediaGroupID: "same", BusinessConnectionID: "business"},
	}
	if count.Load() != 3 || !reflect.DeepEqual(keys, want) {
		t.Fatal(count.Load(), keys)
	}
}

func TestInvalidAlbum(t *testing.T) {
	for _, opts := range []album.Options{
		{}, {MaxGroups: 0, Quiet: time.Second, MaxAge: time.Second}, {MaxGroups: 1, Quiet: 0, MaxAge: time.Second},
		{MaxGroups: 1, Quiet: time.Second, MaxAge: time.Millisecond},
	} {
		if _, err := album.New(opts); err == nil {
			t.Fatal(opts)
		}
	}
	b := newBuffer(t, album.Options{MaxGroups: 1, Quiet: time.Second, MaxAge: time.Second})
	for _, m := range []telego.Message{message(0, "z", 1), message(1, "", 1), message(1, "z", 0)} {
		if _, ok := album.KeyOf(m); ok {
			t.Fatal(m.MessageID)
		}
		if added, err := b.Add(time.Now(), m); added || err == nil {
			t.Fatal(added, err)
		}
	}
}

func ExampleBuffer_FlushDue() {
	b, _ := album.New(album.Options{MaxGroups: 8, Quiet: time.Second, MaxAge: 10 * time.Second})
	now := time.Unix(100, 0)
	_, _ = b.Add(now, message(1, "album", 3))
	_, _ = b.Add(now, message(1, "album", 1))
	for _, group := range b.FlushDue(now.Add(time.Second)) {
		for _, msg := range group.Messages {
			fmt.Println(msg.MessageID)
		}
	}
	// Output:
	// 1
	// 3
}
