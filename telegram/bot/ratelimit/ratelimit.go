// Package ratelimit exposes Telegram Bot API rate-limit evidence without retrying operations.
package ratelimit

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/mymmrac/telego/telegoapi"
)

// RetryAfter returns the positive, representable delay from a Telegram API
// error with code 429, including wrapped errors. It does not retry the request.
func RetryAfter(err error) (time.Duration, bool) {
	var apiErr *telegoapi.Error
	if !errors.As(err, &apiErr) || apiErr == nil ||
		apiErr.ErrorCode != http.StatusTooManyRequests || apiErr.Parameters == nil {
		return 0, false
	}
	seconds := int64(apiErr.Parameters.RetryAfter)
	if seconds <= 0 || seconds > math.MaxInt64/int64(time.Second) {
		return 0, false
	}
	return time.Duration(seconds) * time.Second, true
}
