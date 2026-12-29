# Bot vocabulary

- **Update**: Telegram Bot API event, identified by update_id scoped to its bot.
- **Caller**: optional HTTP transport implementing the native Telego Caller contract.
- **Rate limit**: Telegram API error 429; a positive retry_after specifies a minimum wait.
- **Acknowledgement**: HTTP success or next polling request with offset beyond the event.
- **Callback codec**: typed serializer/deserializer for namespaced inline button payloads.
- **Session**: typed step, draft data, revision and expiry for one dialogue.
- **Revision**: session generation and monotonically increasing version; used in CAS.
- **Transition**: atomic successful replacement of the currently observed revision.
- **Flow**: explicit step-to-handler mapping over an Engine.
- **Command set**: explicit native routes and the corresponding menu descriptions.
- **Readiness**: local admission state, distinct from external service health.
- **Album buffer**: volatile grouping of observed messages, not proof of completeness.
- **Launch identity**: verified fresh Mini App data, not an application login session.
