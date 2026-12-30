# Context

Browse localized FAQ pages and command menus with access and quota middleware. The runtime handles Telegram
ingress; the application decides business authorization, durable state and retries.

`main.go` starts the process. `bot` composes the native handlers and runtime.

This Go module owns its dependency versions and deployment.
