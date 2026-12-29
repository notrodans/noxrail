package dialogue

import (
	"context"
	"errors"
)

// ActiveSession binds an observed session to its engine and key for subsequent
// transitions. It is a runtime handle, not stored state. Step, Data, Revision
// and ExpiresAt describe the observation; changing the exposed Revision cannot
// change the expected revision used by its operations.
type ActiveSession[S comparable, D any] struct {
	Session[S, D]
	engine   *Engine[S, D]
	key      Key
	expected Revision
}

// StartActive creates and binds a new session without replacing a live one.
func (e *Engine[S, D]) StartActive(ctx context.Context, key Key, step S, data D) (ActiveSession[S, D], bool, error) {
	s, ok, err := e.Start(ctx, key, step, data)
	return e.bind(key, s, ok, err)
}

// LoadActive observes and binds the current live session, if any.
func (e *Engine[S, D]) LoadActive(ctx context.Context, key Key) (ActiveSession[S, D], bool, error) {
	s, ok, err := e.Load(ctx, key)
	return e.bind(key, s, ok, err)
}

func (e *Engine[S, D]) bind(key Key, s Session[S, D], ok bool, err error) (ActiveSession[S, D], bool, error) {
	if err != nil || !ok {
		return ActiveSession[S, D]{}, ok, err
	}
	return ActiveSession[S, D]{Session: s, engine: e, key: key, expected: s.Revision}, true, nil
}

// Transition advances the exact observed revision, retaining the old handle
// as a stale observation after success. It returns a new handle and does not
// reload or retry a conflict. Use the returned handle for another transition.
func (s ActiveSession[S, D]) Transition(ctx context.Context, step S, data D) (ActiveSession[S, D], bool, error) {
	if s.engine == nil {
		return ActiveSession[S, D]{}, false, errors.New("dialogue: unbound session")
	}
	next, ok, err := s.engine.Transition(ctx, s.key, s.expected, step, data)
	return s.engine.bind(s.key, next, ok, err)
}

// Finish removes only the observed live revision. A newer or recreated
// session cannot be removed by a stale handle.
func (s ActiveSession[S, D]) Finish(ctx context.Context) (bool, error) {
	if s.engine == nil {
		return false, errors.New("dialogue: unbound session")
	}
	return s.engine.Finish(ctx, s.key, s.expected)
}

// ObservedRevision returns the immutable revision captured by the handle.
// It is intended for adapters binding externally presented actions; ordinary
// transitions do not need to inspect it.
func (s ActiveSession[S, D]) ObservedRevision() Revision {
	return s.expected
}
