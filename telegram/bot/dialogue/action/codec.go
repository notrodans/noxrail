// Package action binds typed inline callbacks to an observed dialogue revision.
package action

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/callback"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
)

type payload[T any] struct {
	revision dialogue.Revision
	value    T
}

// Codec binds buttons and handlers to an engine and an ordinary dialogue scope.
// It never changes domain state by itself. The handler still owns authorization,
// semantic validation and the outcome of its transition.
type Codec[S comparable, D, T any] struct {
	engine *dialogue.Engine[S, D]
	scope  dialogue.Scope
	wire   callback.Codec[payload[T]]
}

// New constructs a revision-bound action codec. The wire contains a compact
// engine-generated session ID, version and typed payload; the entire encoded
// callback obeys Telegram's 64-byte limit. Use short namespaces and values.
func New[S comparable, D, T any](engine *dialogue.Engine[S, D], scope dialogue.Scope, prefix string, encode func(T) (string, error), decode func(string) (T, error)) (Codec[S, D, T], error) {
	if engine == nil || scope.BotID <= 0 || scope.Flow == "" || encode == nil || decode == nil {
		return Codec[S, D, T]{}, errors.New("action: invalid configuration")
	}
	wire, err := callback.New(prefix, func(p payload[T]) (string, error) {
		generation, err := hex.DecodeString(p.revision.Session)
		if err != nil || len(generation) != 16 || hex.EncodeToString(generation) != p.revision.Session || p.revision.Version == 0 {
			return "", errors.New("action: invalid session generation")
		}
		data, err := encode(p.value)
		if err != nil {
			return "", err
		}
		return base64.RawURLEncoding.EncodeToString(generation) + "." + strconv.FormatUint(p.revision.Version, 36) + "." + data, nil
	}, func(raw string) (payload[T], error) {
		id, rest, ok := strings.Cut(raw, ".")
		if !ok {
			return payload[T]{}, errors.New("action: invalid payload")
		}
		version, data, ok := strings.Cut(rest, ".")
		generation, err := base64.RawURLEncoding.Strict().DecodeString(id)
		if !ok || err != nil || len(generation) != 16 || base64.RawURLEncoding.EncodeToString(generation) != id {
			return payload[T]{}, errors.New("action: invalid generation")
		}
		v, err := strconv.ParseUint(version, 36, 64)
		if err != nil || v == 0 || strconv.FormatUint(v, 36) != version {
			return payload[T]{}, errors.New("action: invalid version")
		}
		value, err := decode(data)
		if err != nil {
			return payload[T]{}, err
		}
		return payload[T]{dialogue.Revision{Session: hex.EncodeToString(generation), Version: v}, value}, nil
	})
	if err != nil {
		return Codec[S, D, T]{}, err
	}
	return Codec[S, D, T]{engine: engine, scope: scope, wire: wire}, nil
}

// String binds a string action, leaving semantic validation to the handler.
func String[S comparable, D any](engine *dialogue.Engine[S, D], scope dialogue.Scope, prefix string) (Codec[S, D, string], error) {
	return New(engine, scope, prefix, func(v string) (string, error) { return v, nil }, func(v string) (string, error) { return v, nil })
}

// Button attaches the exact observed revision automatically. Generating another
// button after a successful transition requires the returned session handle.
func (c Codec[S, D, T]) Button(text string, session dialogue.ActiveSession[S, D], value T) (telego.InlineKeyboardButton, error) {
	return c.wire.Button(text, payload[T]{session.ObservedRevision(), value})
}

// Register binds a native callback handler. Malformed, expired, inaccessible
// or stale actions are consumed by default; an optional rejection handler can
// give UI feedback. Store failures and actual handler errors propagate.
// Register specific routes before general handlers. A valid revision is not
// authentication; validate application rights and the action value and step.
func (c Codec[S, D, T]) Register(group *telegohandler.HandlerGroup, handler func(*telegohandler.Context, telego.CallbackQuery, dialogue.ActiveSession[S, D], T) error, onRejected telegohandler.CallbackQueryHandler, predicates ...telegohandler.Predicate) {
	if c.engine == nil || group == nil || handler == nil {
		panic("action: invalid registration")
	}
	reject := func(ctx *telegohandler.Context, q telego.CallbackQuery) error {
		if onRejected == nil {
			return nil
		}
		return onRejected(ctx, q)
	}
	group.HandleCallbackQuery(c.wire.Handler(func(ctx *telegohandler.Context, q telego.CallbackQuery, p payload[T]) error {
		key, ok := c.scope.Callback(q)
		if !ok {
			return reject(ctx, q)
		}
		active, ok, err := c.engine.LoadActive(ctx, key)
		if err != nil {
			return err
		}
		if !ok || active.ObservedRevision() != p.revision {
			return reject(ctx, q)
		}
		return handler(ctx, q, active, p.value)
	}, func(ctx *telegohandler.Context, q telego.CallbackQuery, _ error) error {
		return reject(ctx, q)
	}), append([]telegohandler.Predicate{c.wire.Predicate()}, predicates...)...)
}
