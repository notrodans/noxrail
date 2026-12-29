package dialogue

import (
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// Scope selects the standard per-bot, chat, user, topic and flow session key.
// Use an explicit bot ID from startup; deriving a key never calls Telegram.
// Other ownership models can construct Key directly.
type Scope struct {
	BotID int64
	Flow  string
}

// Message derives the key of an ordinary message's sender.
func (s Scope) Message(m telego.Message) (Key, bool) {
	if m.From == nil || m.SenderChat != nil {
		return Key{}, false
	}
	return s.key(m, m.From.ID)
}

// Callback derives the key of the actor who pressed an ordinary accessible
// message's button, not the sender of the bot message.
func (s Scope) Callback(q telego.CallbackQuery) (Key, bool) {
	if q.Message == nil || !q.Message.IsAccessible() || q.Message.Message() == nil || q.Message.GetMessageID() <= 0 {
		return Key{}, false
	}
	return s.key(*q.Message.Message(), q.From.ID)
}

// Update accepts ordinary incoming messages and callback queries only.
func (s Scope) Update(u telego.Update) (Key, bool) {
	if u.Message != nil {
		return s.Message(*u.Message)
	}
	if u.CallbackQuery != nil {
		return s.Callback(*u.CallbackQuery)
	}
	return Key{}, false
}

func (s Scope) key(m telego.Message, user int64) (Key, bool) {
	// Business and guest messages need a larger key space than ordinary chats.
	if m.BusinessConnectionID != "" || m.GuestQueryID != "" || m.DirectMessagesTopic != nil || m.EphemeralMessageID != 0 {
		return Key{}, false
	}
	key := Key{BotID: s.BotID, ChatID: m.Chat.ID, UserID: user, TopicID: m.MessageThreadID, Flow: s.Flow}
	if key.Validate() != nil {
		return Key{}, false
	}
	return key, true
}

// HandleScoped dispatches to a step using a standard scope, without requiring
// the caller to reconstruct the key for each ordinary update.
func (f *Flow[S, D]) HandleScoped(c *telegohandler.Context, u telego.Update, scope Scope) (bool, error) {
	key, ok := scope.Update(u)
	if !ok {
		return false, nil
	}
	return f.Handle(c, u, key)
}
