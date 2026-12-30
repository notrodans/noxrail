// Package session implements storage for gotd's opaque session data.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	gotdsession "github.com/gotd/td/session"
)

const maxSessionSize = 1 << 20

// File stores one session in a private directory. Writes use a synced
// temporary file and atomic rename on filesystems that support it.
// One application owner must use the path; the mutex is not a process lease.
type File struct {
	path string
	mu   sync.Mutex
}

var _ gotdsession.Storage = (*File)(nil)

// NewFile creates the parent directory with private permissions if needed,
// and rejects a directory accessible to other users. A session file is not
// created until StoreSession is called.
func NewFile(path string) (*File, error) {
	if path == "" {
		return nil, errors.New("session path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(absolute)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := checkDirectory(dir); err != nil {
		return nil, err
	}
	return &File{path: absolute}, nil
}

func checkDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("session directory must be private")
	}
	return nil
}

func checkFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("session file must be private and regular")
	}
	return nil
}

// LoadSession returns independent opaque bytes. A missing file is the only
// case reported as session.ErrNotFound; unreadable or empty files are errors.
func (f *File) LoadSession(ctx context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := checkDirectory(filepath.Dir(f.path)); err != nil {
		return nil, err
	}
	if err := checkFile(f.path); errors.Is(err, os.ErrNotExist) {
		return nil, gotdsession.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	file, err := os.Open(f.path)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxSessionSize+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxSessionSize {
		return nil, errors.New("invalid session size")
	}
	// The native loader treats a missing or older version as ErrNotFound.
	// Do not let an existing broken envelope trigger a new key exchange.
	var header struct{ Version int }
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, fmt.Errorf("decode session envelope: %w", err)
	}
	if header.Version <= 0 {
		return nil, errors.New("invalid session envelope version")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

// StoreSession writes a private replacement without truncating the previous
// file. An empty value explicitly removes the stored session, as used by the
// native client's LogOut, even if its RPC context was canceled. A failure after
// rename or removal does not prove
// that the old value is still present.
func (f *File) StoreSession(ctx context.Context, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); len(data) > 0 && err != nil {
		return err
	}
	if len(data) > maxSessionSize {
		return errors.New("invalid session size")
	}
	dir := filepath.Dir(f.path)
	if err := checkDirectory(dir); err != nil {
		return err
	}
	if err := checkFile(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) == 0 {
		if err := os.Remove(f.path); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		return syncDirectory(dir)
	}
	temp, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer func() { _ = os.Remove(name) }()
	_, writeErr := temp.Write(data)
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(name, f.path); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open session directory after change: %w", err)
	}
	return errors.Join(directory.Sync(), directory.Close())
}
