# Context

Send one photo or a media album from HTTPS image URLs. The runtime handles Telegram
ingress; the application decides business authorization, durable state and retries.

`main.go` starts the process. `bot` composes the native handlers and runtime.

The enclosing Go module owns dependency versions and deployment.
