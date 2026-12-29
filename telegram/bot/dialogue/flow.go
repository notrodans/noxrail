package dialogue

import (
	"errors"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

type StepHandler[S comparable, D any] func(*telegohandler.Context, telego.Update, Session[S, D]) error

// ActiveStepHandler receives a bound observation with transition operations.
type ActiveStepHandler[S comparable, D any] func(*telegohandler.Context, telego.Update, ActiveSession[S, D]) error

// Flow dispatches an update to the handler associated with the current step.
// Register handlers before processing. A missing session is not consumed.
type Flow[S comparable, D any] struct {
	engine   *Engine[S, D]
	handlers map[S]ActiveStepHandler[S, D]
}

// NewFlow creates an empty explicit step-to-handler mapping.
func NewFlow[S comparable, D any](engine *Engine[S, D]) (*Flow[S, D], error) {
	if engine == nil {
		return nil, errors.New("dialogue: nil engine")
	}
	return &Flow[S, D]{engine: engine, handlers: make(map[S]ActiveStepHandler[S, D])}, nil
}

// On registers a single handler for a step before processing starts.
func (f *Flow[S, D]) On(step S, handler StepHandler[S, D]) error {
	if handler == nil {
		return errors.New("dialogue: nil step handler")
	}
	return f.OnActive(step, func(c *telegohandler.Context, u telego.Update, s ActiveSession[S, D]) error {
		return handler(c, u, s.Session)
	})
}

// OnActive registers a handler that can transition or finish its observed session
// directly. It shares the same step registry as On.
func (f *Flow[S, D]) OnActive(step S, handler ActiveStepHandler[S, D]) error {
	if handler == nil {
		return errors.New("dialogue: nil step handler")
	}
	if _, exists := f.handlers[step]; exists {
		return errors.New("dialogue: duplicate step handler")
	}
	f.handlers[step] = handler
	return nil
}

// Handle returns false for a missing/expired session. An active session with no
// registered step is an application error, not silently discarded work.
func (f *Flow[S, D]) Handle(ctx *telegohandler.Context, update telego.Update, key Key) (bool, error) {
	session, ok, err := f.engine.LoadActive(ctx, key)
	if err != nil || !ok {
		return ok, err
	}
	handler, ok := f.handlers[session.Step]
	if !ok {
		return true, errors.New("dialogue: no handler for current step")
	}
	return true, handler(ctx, update, session)
}
