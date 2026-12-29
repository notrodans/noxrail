package ui

import "github.com/mymmrac/telego"

// SendTarget addresses a new ordinary message to the source chat and topic.
// Business and guest messages need native parameters outside Target.
func SendTarget(m telego.Message) (Target, bool) {
	if m.Chat.ID == 0 || m.MessageThreadID < 0 || m.BusinessConnectionID != "" || m.GuestQueryID != "" || m.DirectMessagesTopic != nil || m.EphemeralMessageID != 0 {
		return Target{}, false
	}
	return Target{ChatID: telego.ChatID{ID: m.Chat.ID}, MessageThreadID: m.MessageThreadID}, true
}

// EditTarget addresses the ordinary accessible message that originated a
// callback. It rejects inline, inaccessible and unsupported business messages
// instead of accidentally sending a new message.
func EditTarget(q telego.CallbackQuery) (Target, bool) {
	if q.Message == nil || !q.Message.IsAccessible() || q.Message.Message() == nil {
		return Target{}, false
	}
	m := q.Message.Message()
	target, ok := SendTarget(*m)
	if !ok || m.MessageID <= 0 {
		return Target{}, false
	}
	target.MessageID = m.MessageID
	return target, true
}
