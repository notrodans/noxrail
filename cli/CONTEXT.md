# CLI context

The CLI creates application source and local development configuration from an
embedded bot template. It is a development tool, not a runtime dependency.

Standalone mode creates a Go module pinned to published library versions and
resolves its dependencies. Context mode resolves the closest Go module and
generates a package tree without changing its dependency manifests or deployment.
Each target must be new. The generated code belongs to its application.

The examples are standalone projects at the repository root. They exercise the
published library outside the workspace and the candidate library in workspace tests.
