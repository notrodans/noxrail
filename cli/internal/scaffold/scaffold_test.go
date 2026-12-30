package scaffold

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStandalone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "echo")
	var out bytes.Buffer
	if err := Run(t.Context(), []string{"new", "bot", "--module", "example.com/echo", dir}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "mise run dev") {
		t.Fatal(out.String())
	}
	for _, path := range []string{
		"go.mod", "go.sum", "main.go", "bot/bot.go", "bot/bot_test.go",
		".env.example", ".gitignore", "mise.toml", "air.toml", "Dockerfile", ".dockerignore",
		"README.md", "AGENTS.md", "CONTEXT.md", "VOCABULARY.md",
	} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if !strings.Contains(read(t, dir, "go.mod"), botModule+" "+botVersion) {
		t.Fatal("dependency not pinned")
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected secret file", err)
	}
	checkBuild(t, dir)
	before := read(t, dir, "bot/bot.go")
	if err := Run(t.Context(), []string{"new", "bot", "--module", "example.com/other", dir}, &out); err == nil {
		t.Fatal("replaced existing bot")
	}
	if read(t, dir, "bot/bot.go") != before {
		t.Fatal("existing source changed")
	}
}

func TestExistingContext(t *testing.T) {
	parent := t.TempDir()
	mod := "module example.com/project\n\ngo 1.26.12\n\nrequire " + botModule + " " + botVersion + "\n"
	write(t, parent, "go.mod", mod)
	contexts := filepath.Join(parent, "internal/contexts")
	if err := os.MkdirAll(contexts, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(contexts, "supportbot")
	var out bytes.Buffer
	if err := Run(t.Context(), []string{"new", "bot", "--context", dir}, &out); err != nil {
		t.Fatal(err)
	}
	if read(t, parent, "go.mod") != mod {
		t.Fatal("parent Go module changed")
	}
	for _, name := range []string{"go.mod", "go.sum", "Dockerfile", ".dockerignore"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(name, err)
		}
	}
	if !strings.Contains(read(t, dir, "main.go"), "example.com/project/internal/contexts/supportbot/bot") {
		t.Fatal("wrong embedded import path")
	}
	if !strings.Contains(out.String(), "enclosing Go module") {
		t.Fatal(out.String())
	}
	if _, err := goCommand(t.Context(), parent, "mod", "tidy"); err != nil {
		t.Fatal(err)
	}
	checkBuild(t, dir)
}

func TestInvalidRequests(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{
		{"unknown"}, {"new", "website"}, {"new", "bot"},
		{"new", "bot", "--context", "--module", "example.com/bot", filepath.Join(root, "bot")},
		{"new", "bot", "--unknown"}, {"new", "bot", "--module", "invalid path", filepath.Join(root, "bot")},
		{"new", "bot", "--module", "example.com/bot", filepath.Join(root, "Bad Name")},
		{"new", "bot", "--module", "example.com/bot", filepath.Join(root, "missing", "bot")},
		{"new", "bot", "--context", filepath.Join(root, "bot")},
	} {
		var out bytes.Buffer
		if err := Run(t.Context(), args, &out); err == nil {
			t.Fatalf("accepted invalid arguments %q", args)
		}
	}
	for _, args := range [][]string{nil, {"--help"}, {"new", "bot", "--help"}} {
		var out bytes.Buffer
		if err := Run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), "usage:") {
			t.Fatal(args, err, out.String())
		}
	}
}

func TestGenerationFailureLeavesNoTarget(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "bot")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := generate(ctx, dir, "example.com/bot", false); err == nil {
		t.Fatal("expected cancelled dependency resolution")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("generated partial directory remains", err)
	}
	write(t, root, "go.mod", "not a go module")
	if _, err := generate(t.Context(), dir, "", true); err == nil {
		t.Fatal("accepted malformed Go module")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("generated partial context remains", err)
	}
}

func checkBuild(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"test", "-mod=readonly", "./..."}, {"build", "-mod=readonly", "./..."}} {
		if _, err := goCommand(t.Context(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}
