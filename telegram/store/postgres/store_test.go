package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/storetest"
	store "github.com/notrodans/noxrail/telegram/store/postgres"
)

func fixture(t *testing.T) string {
	t.Helper()
	initdb, err := exec.LookPath("initdb")
	if err != nil {
		pgconfig, lookupErr := exec.LookPath("pg_config")
		if lookupErr != nil {
			t.Skip("PostgreSQL binaries unavailable")
		}
		path, lookupErr := exec.CommandContext(t.Context(), pgconfig, "--bindir").Output()
		if lookupErr != nil {
			t.Fatal(lookupErr)
		}
		initdb = filepath.Join(strings.TrimSpace(string(path)), "initdb")
		if _, lookupErr = os.Stat(initdb); lookupErr != nil {
			t.Skip("PostgreSQL binaries unavailable")
		}
	}
	dir, err := os.MkdirTemp("", "noxrail-pg-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	data := filepath.Join(dir, "data")
	if out, err := exec.CommandContext(t.Context(), initdb, "-D", data, "--no-locale", "--auth=trust", "--username=noxrail").CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v: %s", err, out)
	}
	pgctl := filepath.Join(filepath.Dir(initdb), "pg_ctl")
	if out, err := exec.CommandContext(t.Context(), pgctl, "-D", data, "-l", filepath.Join(dir, "postgres.log"), "-o", "-h '' -k "+dir+" -p 5432 -c fsync=off", "-w", "start").CombinedOutput(); err != nil {
		t.Fatalf("pg_ctl: %v: %s", err, out)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, pgctl, "-D", data, "-m", "fast", "-w", "stop").CombinedOutput(); err != nil {
			t.Errorf("stop PostgreSQL fixture: %v: %s", err, out)
		}
	})
	return fmt.Sprintf("host=%s port=5432 user=noxrail dbname=postgres sslmode=disable", dir)
}

func openDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.ExecContext(t.Context(), store.Schema); err != nil {
		t.Fatal(err)
	}
	return db
}

func newStore(t *testing.T, db store.Executor, namespace string) *store.Store {
	t.Helper()
	s, err := store.New(db, namespace)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestContract(t *testing.T) {
	db := openDB(t, fixture(t))
	storetest.Run(t, func(t *testing.T) dialogue.Store { return newStore(t, db, t.Name()) })
}

func TestConcurrentCreationAndCASAcrossConnections(t *testing.T) {
	dsn := fixture(t)
	a := newStore(t, openDB(t, dsn), "shared")
	b := newStore(t, openDB(t, dsn), "shared")
	ctx := t.Context()
	now := time.Now()
	key := dialogue.Key{BotID: 1, ChatID: -2, UserID: 3, Flow: "race"}
	initial := dialogue.Record{Revision: dialogue.Revision{Session: "gen", Version: 1}, ExpiresAt: now.Add(time.Minute)}
	next := initial
	next.Revision.Version = 2
	for _, create := range []bool{true, false} {
		var wins atomic.Int32
		var wg sync.WaitGroup
		for i := range 32 {
			s := a
			if i%2 == 1 {
				s = b
			}
			wg.Go(func() {
				var ok bool
				var err error
				if create {
					ok, err = s.Create(ctx, key, initial, now)
				} else {
					ok, err = s.CompareAndSwap(ctx, key, initial.Revision, &next, now)
				}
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
			t.Fatalf("create=%v wins=%d", create, wins.Load())
		}
	}
	got, ok, err := a.Load(ctx, key, now)
	if err != nil || !ok || got.Revision != next.Revision {
		t.Fatal(got, ok, err)
	}
}

func TestTransactions(t *testing.T) {
	db := openDB(t, fixture(t))
	ctx := t.Context()
	now := time.Now()
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "tx"}
	initial := dialogue.Record{Revision: dialogue.Revision{Session: "gen", Version: 1}, ExpiresAt: now.Add(time.Minute)}
	s := newStore(t, db, "shared")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	tentative := newStore(t, tx, "shared")
	if ok, err := tentative.Create(ctx, key, initial, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Load(ctx, key, now); err != nil || ok {
		t.Fatal(ok, err)
	}
	if ok, err := s.Create(ctx, key, initial, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	tentative = newStore(t, tx, "shared")
	next := initial
	next.Revision.Version++
	if ok, err := tentative.CompareAndSwap(ctx, key, initial.Revision, &next, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.Load(ctx, key, now); err != nil || !ok || got.Revision != next.Revision {
		t.Fatal(got, ok, err)
	}
	if ok, err := tentative.CompareAndSwap(ctx, key, next.Revision, nil, now); !errors.Is(err, sql.ErrTxDone) || ok {
		t.Fatal(ok, err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := newStore(t, tx, "shared").CompareAndSwap(ctx, key, next.Revision, nil, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.Load(ctx, key, now); err != nil || !ok || got.Revision != next.Revision {
		t.Fatal(got, ok, err)
	}
}

func TestBinaryRevisionExpiryAndNamespace(t *testing.T) {
	db := openDB(t, fixture(t))
	a := newStore(t, db, "a\x00")
	b := newStore(t, db, "b")
	ctx := t.Context()
	now := time.Unix(100, 999999998)
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "flow\x00"}
	r := dialogue.Record{Revision: dialogue.Revision{Session: "gen\x00", Version: ^uint64(0) - 1}, ExpiresAt: now.Add(time.Nanosecond), Payload: []byte{0, 255}}
	if ok, err := a.Create(ctx, key, r, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := b.Create(ctx, key, r, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	got, ok, err := a.Load(ctx, key, now)
	if err != nil || !ok || got.Revision != r.Revision || !got.ExpiresAt.Equal(r.ExpiresAt) || len(got.Payload) != 2 || got.Payload[1] != 255 {
		t.Fatal(got, ok, err)
	}
	if _, ok, err := a.Load(ctx, key, r.ExpiresAt); err != nil || ok {
		t.Fatal(ok, err)
	}
	if ok, err := a.CompareAndSwap(ctx, key, r.Revision, nil, r.ExpiresAt); err != nil || ok {
		t.Fatal(ok, err)
	}
	next := r
	next.Revision.Version++
	next.ExpiresAt = now.Add(time.Second)
	if ok, err := b.CompareAndSwap(ctx, key, r.Revision, &next, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if n, err := a.PurgeExpired(ctx, r.ExpiresAt); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := b.PurgeExpired(ctx, r.ExpiresAt); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, ok, err := b.Load(ctx, key, r.ExpiresAt); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := b.CompareAndSwap(ctx, key, next.Revision, nil, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestValidation(t *testing.T) {
	var nilDB *sql.DB
	var nilTx *sql.Tx
	for _, db := range []store.Executor{nil, nilDB, nilTx} {
		if _, err := store.New(db, "ns"); err == nil {
			t.Fatal("accepted nil executor")
		}
	}
	db := openDB(t, fixture(t))
	if _, err := store.New(db, ""); err == nil {
		t.Fatal("accepted empty namespace")
	}
	s := newStore(t, db, "validation")
	ctx := t.Context()
	now := time.Now()
	invalid := dialogue.Key{}
	if _, _, err := s.Load(ctx, invalid, now); err == nil {
		t.Fatal("accepted invalid key")
	}
	if _, err := s.Create(ctx, invalid, dialogue.Record{}, now); err == nil {
		t.Fatal("accepted invalid record")
	}
	if _, err := s.CompareAndSwap(ctx, invalid, dialogue.Revision{}, nil, now); err == nil {
		t.Fatal("accepted invalid revision")
	}
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "error"}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(ctx, key, now); err == nil {
		t.Fatal("ignored database failure")
	}
	if _, err := s.PurgeExpired(ctx, now); err == nil {
		t.Fatal("ignored database failure")
	}
}

func TestLoadRejectsCorruptRevision(t *testing.T) {
	db := openDB(t, fixture(t))
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, "DROP TABLE noxrail_dialogue"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, strings.Replace(store.Schema, " CHECK (length(revision) = 8)", "", 1)); err != nil {
		t.Fatal(err)
	}
	s := newStore(t, db, "restore")
	now := time.Unix(100, 0)
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "restore"}
	for _, tc := range []struct {
		name      string
		revision  []byte
		wantError bool
	}{
		{"truncated version", []byte{1}, true},
		{"zero version", make([]byte, 8), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.ExecContext(ctx, "DELETE FROM noxrail_dialogue"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO noxrail_dialogue (namespace, storage_key, session_id, revision, expires_sec, expires_nano) VALUES ($1, $2, $3, $4, $5, $6)", []byte("restore"), []byte(key.StorageKey()), []byte("gen"), tc.revision, now.Unix()+60, 0); err != nil {
				t.Fatal(err)
			}
			got, ok, err := s.Load(ctx, key, now)
			if ok || got.Revision.Version != 0 || (err != nil) != tc.wantError {
				t.Fatalf("record=%#v ok=%v error=%v", got, ok, err)
			}
		})
	}
}
