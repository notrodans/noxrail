# faq

Browse localized FAQ pages and command menus with access and quota middleware.

## Develop

Use Go 1.26.12 or newer and [mise](https://mise.jdx.dev/).

This example is a standalone Go module. It depends on the published Noxrail release.

From this directory, create `.env` from `.env.example` and set a dedicated
development token. Use a single ingress per token.

```sh
cp .env.example .env
mise run test
mise run dev
```

Use `-sync-commands` to publish command menus explicitly.

Run without Air using an exported token:

```sh
GOWORK=off go run .
```

For webhook mode, provide the webhook secret and register the external HTTPS URL
with Telegram separately.

```sh
GOWORK=off go run . -mode webhook -listen 127.0.0.1:8080 -path /telegram
```

## Container

```sh
docker build -t faq .
```

See [CONTEXT.md](CONTEXT.md) for ownership and [AGENTS.md](AGENTS.md) for development.
