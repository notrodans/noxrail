// Package mtproto constructs native gotd clients for explicitly owned sessions.
package mtproto

import (
	"context"
	"errors"
	"strings"

	"github.com/gotd/td/telegram"
)

// New constructs an unstarted, single-use client. The application supplies
// storage explicitly, including session.StorageMemory for a temporary session.
// By default, confirmed loss of authorization stops the client. A caller can
// override that policy with the native OnAuthLost option.
func New(appID int, appHash string, options telegram.Options) (*telegram.Client, error) {
	if appID <= 0 {
		return nil, errors.New("MTProto application ID must be positive")
	}
	if strings.TrimSpace(appHash) == "" {
		return nil, errors.New("MTProto application hash is required")
	}
	if options.SessionStorage == nil {
		return nil, errors.New("MTProto session storage is required")
	}
	if options.OnAuthLost == nil {
		options.OnAuthLost = stopOnAuthLost
	}
	return telegram.NewClient(appID, appHash, options), nil
}

func stopOnAuthLost(_ context.Context, err error) error {
	return err
}
