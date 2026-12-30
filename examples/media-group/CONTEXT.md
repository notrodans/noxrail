# Context

Send one photo or a media album from HTTPS image URLs. The runtime handles Telegram
ingress; the application decides business authorization, durable state and retries.

`main.go` starts the process. `bot` composes the native handlers and runtime.

This Go module owns its dependency versions and deployment.
