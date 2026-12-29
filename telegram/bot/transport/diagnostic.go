package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/mymmrac/telego/telegoapi"
	"github.com/notrodans/noxrail/telegram/bot/ratelimit"
)

// Diagnostic returns log text using only locally constructed transport messages,
// native numeric API fields and known Go error facts. Arbitrary error strings,
// URLs, provider descriptions and input values are omitted. It does not replace
// or modify err: retain err for errors.Is and errors.As and make application
// decisions separately. Native API codes alone do not verify HTTP outcomes.
// A nil error returns an empty string.
func Diagnostic(err error) string {
	if err == nil {
		return ""
	}
	var f *failure
	if errors.As(err, &f) && f != nil {
		return f.message
	}
	var apiErr *telegoapi.Error
	if errors.As(err, &apiErr) && apiErr != nil {
		if delay, ok := ratelimit.RetryAfter(err); ok {
			return fmt.Sprintf("Telegram API %d: retry after %s", apiErr.ErrorCode, delay)
		}
		return fmt.Sprintf("Telegram API %d", apiErr.ErrorCode)
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, io.ErrUnexpectedEOF, io.EOF, os.ErrDeadlineExceeded} {
		if errors.Is(err, cause) {
			return cause.Error()
		}
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) && syntax != nil {
		return fmt.Sprintf("invalid JSON at byte %d", syntax.Offset)
	}
	var mismatch *json.UnmarshalTypeError
	if errors.As(err, &mismatch) && mismatch != nil {
		return fmt.Sprintf("invalid JSON value at byte %d", mismatch.Offset)
	}
	for {
		if detail, ok := socketDiagnostic(err); ok {
			return detail
		}
		next := errors.Unwrap(err)
		if next == nil {
			return fmt.Sprintf("operation failed (%T)", err)
		}
		err = next
	}
}
