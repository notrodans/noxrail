// Package scaffold creates an application-owned Telegram bot from a local template.
package scaffold

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

const usage = "usage: noxrail new bot (--module <module-path> | --context) <directory>"
const botModule = "github.com/notrodans/noxrail/telegram/bot"
const botVersion = "v0.3.0"

//go:embed all:template
var files embed.FS

var directoryName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var modulePath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]*(/[A-Za-z0-9][A-Za-z0-9._~-]*)+$`)

type input struct {
	Name, ImportPath, ModulePath, BotVersion string
	Context                                  bool
}

// Run parses the CLI command. Generation never changes an existing module or directory.
func Run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if len(args) < 2 || args[0] != "new" || args[1] != "bot" {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("new bot", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.Usage = func() { _, _ = fmt.Fprintln(out, usage) }
	module := flags.String("module", "", "create a standalone Go module")
	nested := flags.Bool("context", false, "use the closest enclosing go.mod")
	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 || (*module == "" && !*nested) || (*module != "" && *nested) {
		return errors.New(usage)
	}
	dir, err := generate(ctx, flags.Arg(0), *module, *nested)
	if err != nil {
		return err
	}
	// Progress output is informational; generation has already succeeded.
	_, _ = fmt.Fprintf(out, "Created %s\n", dir)
	if *nested {
		_, _ = fmt.Fprintf(out, "In the enclosing Go module, add %s@%s if needed, then run go mod tidy.\n", botModule, botVersion)
	}
	_, _ = fmt.Fprintln(out, "From the bot directory: go test ./...; mise run dev (set TELEGRAM_TOKEN first)")
	return nil
}

func generate(ctx context.Context, dir, module string, nested bool) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	// Resolve the existing parent before deriving the import path.
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", fmt.Errorf("resolve target parent: %w", err)
	}
	name := filepath.Base(abs)
	abs = filepath.Join(parent, name)
	if !directoryName.MatchString(name) {
		return "", fmt.Errorf("invalid bot directory name %q", name)
	}
	data := input{Name: name, ModulePath: module, ImportPath: module, BotVersion: botVersion, Context: nested}
	if nested {
		root, enclosing, err := enclosingModule(ctx, parent)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return "", err
		}
		data.ModulePath = enclosing
		data.ImportPath = enclosing + "/" + filepath.ToSlash(rel)
	}
	if !modulePath.MatchString(data.ImportPath) {
		return "", fmt.Errorf("invalid Go import path %q", data.ImportPath)
	}
	// The exclusive mkdir is the ownership boundary. No existing target is modified.
	if err := os.Mkdir(abs, 0o755); err != nil {
		return "", fmt.Errorf("create bot directory: %w", err)
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(abs)
		}
	}()
	if err := render(abs, data); err != nil {
		return "", err
	}
	if !nested {
		if _, err := goCommand(ctx, abs, "mod", "tidy"); err != nil {
			return "", err
		}
	}
	complete = true
	return abs, nil
}

func enclosingModule(ctx context.Context, dir string) (string, string, error) {
	for {
		mod := filepath.Join(dir, "go.mod")
		if info, err := os.Stat(mod); err == nil {
			if !info.Mode().IsRegular() {
				return "", "", fmt.Errorf("%s is not a regular file", mod)
			}
			output, err := goCommand(ctx, dir, "mod", "edit", "-json")
			if err != nil {
				return "", "", err
			}
			var parsed struct{ Module struct{ Path string } }
			if err := json.Unmarshal(output, &parsed); err != nil {
				return "", "", err
			}
			return dir, parsed.Module.Path, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", errors.New("--context requires an enclosing go.mod")
		}
		dir = parent
	}
}

func goCommand(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	// Resolve the enclosing module or the new standalone module, not a workspace.
	cmd.Env = append(os.Environ(), "GOWORK=off")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return output, nil
}

func render(dir string, data input) error {
	return fs.WalkDir(files, "template", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name := strings.TrimSuffix(strings.TrimPrefix(path, "template/"), ".tmpl")
		if data.Context && (name == "go.mod" || name == "Dockerfile" || name == ".dockerignore") {
			return nil
		}
		t, err := template.ParseFS(files, path)
		if err != nil {
			return err
		}
		var rendered bytes.Buffer
		if err := t.Execute(&rendered, data); err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		content := rendered.Bytes()
		if strings.HasSuffix(name, ".go") {
			content, err = format.Source(content)
			if err != nil {
				return fmt.Errorf("format %s: %w", name, err)
			}
		}
		return os.WriteFile(target, content, 0o644)
	})
}
