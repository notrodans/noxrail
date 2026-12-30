# CLI context

The CLI creates application source and local development configuration from an
embedded bot template. It is a development tool, not a runtime dependency.

Standalone mode creates a Go module pinned to published library versions and
resolves its dependencies. Context mode resolves the closest Go module and
generates a package tree without changing its dependency manifests or deployment.
Each target must be new. The generated code belongs to its application.

The examples are context-mode projects in the bot module. Their handlers and tests
exercise native APIs; each uses the generated local development configuration.
