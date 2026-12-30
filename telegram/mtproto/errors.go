package mtproto

import (
	"time"

	"github.com/gotd/td/tgerr"
)

// FloodWait reports a positive Telegram flood-wait interval. It does not
// sleep, retry a request, switch accounts or change application state.
func FloodWait(err error) (time.Duration, bool) {
	rpc, ok := tgerr.As(err)
	if !ok || rpc == nil || rpc.Code != 420 ||
		!rpc.IsOneOf(tgerr.ErrFloodWait, tgerr.ErrPremiumFloodWait) {
		return 0, false
	}
	seconds := int64(rpc.Argument)
	if seconds <= 0 || seconds > int64(time.Duration(1<<63-1)/time.Second) {
		return 0, false
	}
	return time.Duration(seconds) * time.Second, true
}
