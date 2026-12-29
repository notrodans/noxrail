// Package postgres stores dialogue state in a caller-owned SQL database.
package postgres

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"time"

	"github.com/notrodans/noxrail/telegram/bot/dialogue"
)

// Schema creates the dialogue table. Apply it through application migrations
// before constructing a store. Select the intended database/schema explicitly.
const Schema = `
CREATE TABLE IF NOT EXISTS noxrail_dialogue (
	namespace BYTEA NOT NULL,
	storage_key BYTEA NOT NULL,
	session_id BYTEA NOT NULL,
	revision BYTEA NOT NULL CHECK (length(revision) = 8),
	expires_sec BIGINT NOT NULL,
	expires_nano INTEGER NOT NULL CHECK (expires_nano >= 0 AND expires_nano < 1000000000),
	payload BYTEA,
	PRIMARY KEY (namespace, storage_key)
)`

// Executor is implemented by *sql.DB and *sql.Tx. The application owns the
// connection and any transaction; a successful write inside a transaction is
// not committed until the caller commits it.
type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Store implements atomic dialogue records in a caller-owned SQL database.
type Store struct {
	db        Executor
	namespace []byte
}

var _ dialogue.Store = (*Store)(nil)

// New selects a nonempty namespace in a database containing Schema.
// It performs no I/O and does not take ownership of the executor.
func New(db Executor, namespace string) (*Store, error) {
	if db == nil || namespace == "" {
		return nil, errors.New("postgres dialogue: database and namespace required")
	}
	switch conn := db.(type) {
	case *sql.DB:
		if conn == nil {
			return nil, errors.New("postgres dialogue: nil database")
		}
	case *sql.Tx:
		if conn == nil {
			return nil, errors.New("postgres dialogue: nil transaction")
		}
	}
	return &Store{db: db, namespace: []byte(namespace)}, nil
}

func revision(version uint64) []byte {
	return binary.BigEndian.AppendUint64(nil, version)
}

func (s *Store) Load(ctx context.Context, key dialogue.Key, now time.Time) (dialogue.Record, bool, error) {
	if err := key.Validate(); err != nil {
		return dialogue.Record{}, false, err
	}
	var session, version, payload []byte
	var sec int64
	var nano int
	err := s.db.QueryRowContext(ctx, `
SELECT session_id, revision, expires_sec, expires_nano, payload
FROM noxrail_dialogue
WHERE namespace = $1 AND storage_key = $2 AND (expires_sec, expires_nano) > ($3, $4)`,
		s.namespace, []byte(key.StorageKey()), now.Unix(), now.Nanosecond()).Scan(&session, &version, &sec, &nano, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return dialogue.Record{}, false, nil
	}
	if err != nil {
		return dialogue.Record{}, false, err
	}
	if len(version) != 8 {
		return dialogue.Record{}, false, errors.New("postgres dialogue: invalid stored revision")
	}
	r := dialogue.Record{
		Revision:  dialogue.Revision{Session: string(session), Version: binary.BigEndian.Uint64(version)},
		ExpiresAt: time.Unix(sec, int64(nano)),
		Payload:   payload,
	}
	if !r.Live(now) {
		return dialogue.Record{}, false, nil
	}
	return r, true, nil
}

func (s *Store) Create(ctx context.Context, key dialogue.Key, r dialogue.Record, now time.Time) (bool, error) {
	if err := dialogue.ValidateWrite(key, r, now); err != nil {
		return false, err
	}
	return changed(s.db.ExecContext(ctx, `
INSERT INTO noxrail_dialogue
(namespace, storage_key, session_id, revision, expires_sec, expires_nano, payload)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (namespace, storage_key) DO UPDATE SET
session_id = excluded.session_id, revision = excluded.revision,
expires_sec = excluded.expires_sec, expires_nano = excluded.expires_nano, payload = excluded.payload
WHERE (noxrail_dialogue.expires_sec, noxrail_dialogue.expires_nano) <= ($8, $9)`,
		s.namespace, []byte(key.StorageKey()), []byte(r.Revision.Session), revision(r.Revision.Version),
		r.ExpiresAt.Unix(), r.ExpiresAt.Nanosecond(), r.Payload, now.Unix(), now.Nanosecond()))
}

func (s *Store) CompareAndSwap(ctx context.Context, key dialogue.Key, expected dialogue.Revision, next *dialogue.Record, now time.Time) (bool, error) {
	if err := dialogue.ValidateReplacement(key, expected, next, now); err != nil {
		return false, err
	}
	if next == nil {
		return changed(s.db.ExecContext(ctx, `
DELETE FROM noxrail_dialogue
WHERE namespace = $1 AND storage_key = $2 AND session_id = $3 AND revision = $4
AND (expires_sec, expires_nano) > ($5, $6)`,
			s.namespace, []byte(key.StorageKey()), []byte(expected.Session), revision(expected.Version), now.Unix(), now.Nanosecond()))
	}
	return changed(s.db.ExecContext(ctx, `
UPDATE noxrail_dialogue
SET revision = $7, expires_sec = $8, expires_nano = $9, payload = $10
WHERE namespace = $1 AND storage_key = $2 AND session_id = $3 AND revision = $4
AND (expires_sec, expires_nano) > ($5, $6)`,
		s.namespace, []byte(key.StorageKey()), []byte(expected.Session), revision(expected.Version), now.Unix(), now.Nanosecond(),
		revision(next.Revision.Version), next.ExpiresAt.Unix(), next.ExpiresAt.Nanosecond(), next.Payload))
}

func changed(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1 && err == nil, err
}

// PurgeExpired removes logically expired records in this namespace. Schedule
// it as application housekeeping; it never removes an unexpired record.
func (s *Store) PurgeExpired(ctx context.Context, now time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
DELETE FROM noxrail_dialogue WHERE namespace = $1 AND (expires_sec, expires_nano) <= ($2, $3)`,
		s.namespace, now.Unix(), now.Nanosecond())
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
