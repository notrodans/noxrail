package session

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	gotdsession "github.com/gotd/td/session"
)

func TestFileRoundtrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "account.json")
	store, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadSession(ctx); !errors.Is(err, gotdsession.ErrNotFound) {
		t.Fatalf("missing session: %v", err)
	}
	loader := gotdsession.Loader{Storage: store}
	if err := loader.Save(ctx, &gotdsession.Data{DC: 2, AuthKey: []byte("fixture")}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("private file: %v %v", info, err)
	}
	reopened, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	loader.Storage = reopened
	data, err := loader.Load(ctx)
	if err != nil || data.DC != 2 || !bytes.Equal(data.AuthKey, []byte("fixture")) {
		t.Fatalf("session did not survive reopen: %v", err)
	}
	if err := loader.Save(ctx, &gotdsession.Data{DC: 3, AuthKey: []byte("new fixture")}); err != nil {
		t.Fatal(err)
	}
	data, err = loader.Load(ctx)
	if err != nil || data.DC != 3 {
		t.Fatalf("replacement: %v", err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatalf("temporary file remained: %v %v", files, err)
	}
}

func TestFileInvalidAndCanceled(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "account")
	store, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := []byte(`{"Version":1,"Data":{"DC":2}}`)
	if err := store.StoreSession(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreSession(ctx, make([]byte, maxSessionSize+1)); err == nil {
		t.Fatal("oversized data accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.StoreSession(canceled, []byte("new")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel write: %v", err)
	}
	if _, err := store.LoadSession(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel read: %v", err)
	}
	data, err := store.LoadSession(ctx)
	if err != nil || !bytes.Equal(data, old) {
		t.Fatal("failed write damaged existing file")
	}
	for _, bad := range [][]byte{nil, make([]byte, maxSessionSize+1), []byte("{}"), []byte("broken"), []byte(`{"Version":0}`)} {
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.LoadSession(ctx); err == nil || errors.Is(err, gotdsession.ErrNotFound) {
			t.Fatalf("existing invalid file considered missing: %v", err)
		}
	}
}

func TestFileRejectsUnsafePaths(t *testing.T) {
	ctx := context.Background()
	if _, err := NewFile(""); err == nil {
		t.Fatal("empty path accepted")
	}
	dir := filepath.Join(t.TempDir(), "public")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFile(filepath.Join(dir, "account")); err == nil {
		t.Fatal("public directory accepted")
	}
	path := filepath.Join(t.TempDir(), "private", "account")
	store, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(filepath.Dir(path), "target")
	if err := os.WriteFile(target, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadSession(ctx); err == nil {
		t.Fatal("symlink read accepted")
	}
	if err := store.StoreSession(ctx, []byte("bad")); err == nil {
		t.Fatal("symlink write accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadSession(ctx); err == nil {
		t.Fatal("public file read accepted")
	}
	if err := store.StoreSession(ctx, []byte("bad")); err == nil {
		t.Fatal("public file write accepted")
	}
	if err := os.Chmod(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadSession(ctx); err == nil {
		t.Fatal("changed directory accepted")
	}
	if err := store.StoreSession(ctx, []byte("bad")); err == nil {
		t.Fatal("changed directory accepted")
	}
}

func TestFileConcurrentReplacement(t *testing.T) {
	ctx := context.Background()
	store, err := NewFile(filepath.Join(t.TempDir(), "private", "account"))
	if err != nil {
		t.Fatal(err)
	}
	a := append([]byte(`{"Version":1,"Data":{"Addr":"`), bytes.Repeat([]byte("a"), 4096)...)
	a = append(a, []byte(`"}}`)...)
	b := append([]byte(`{"Version":1,"Data":{"Addr":"`), bytes.Repeat([]byte("b"), 4096)...)
	b = append(b, []byte(`"}}`)...)
	if err := store.StoreSession(ctx, a); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := range 10 {
		group.Go(func() {
			value := a
			if i%2 == 1 {
				value = b
			}
			if err := store.StoreSession(ctx, value); err != nil {
				t.Error(err)
			}
			got, err := store.LoadSession(ctx)
			if err != nil || (!bytes.Equal(got, a) && !bytes.Equal(got, b)) {
				t.Errorf("partial replacement: %v", err)
			}
		})
	}
	group.Wait()
}

func TestFileExplicitRemoval(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "account")
	store, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreSession(ctx, []byte(`{"Version":1,"Data":{"DC":2}}`)); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for i := 0; i < 2; i++ {
		if err := store.StoreSession(canceled, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("session not removed: %v", err)
		}
		if _, err := store.LoadSession(ctx); !errors.Is(err, gotdsession.ErrNotFound) {
			t.Fatalf("removed session: %v", err)
		}
	}
}
