// Package command binds named native handlers and builds their Telegram command menus.
package command

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/mymmrac/telego/telegoutil"
)

// Definition describes one command. BotCommand.Command excludes the slash. Descriptions
// are display metadata only, not an access policy. Predicates restrict routing.
type Definition struct {
	telego.BotCommand
	Translations map[string]string
	Handler      telegohandler.MessageHandler
	Predicates   []telegohandler.Predicate
}

// Set is an ordered collection of command definitions. Applications can
// compose subsets for different command menus without registering routes twice.
type Set []Definition

// Register binds commands to a native group during startup. Commands addressed
// to another bot do not match. An empty username accepts only unaddressed
// commands; otherwise supply the bot username without @. Register specific
// commands before general message handlers.
func (s Set) Register(root *telegohandler.HandlerGroup, username string) error {
	if root == nil {
		return errors.New("command: nil handler group")
	}
	if err := s.validateNames(); err != nil {
		return err
	}
	for _, def := range s {
		if def.Handler == nil {
			return fmt.Errorf("command: missing handler for %q", def.Command)
		}
		for _, predicate := range def.Predicates {
			if predicate == nil {
				return fmt.Errorf("command: nil predicate for %q", def.Command)
			}
		}
	}
	for _, def := range s {
		match := func(_ context.Context, u telego.Update) bool {
			if u.Message == nil {
				return false
			}
			name, addressed, _ := telegoutil.ParseCommandPayload(u.Message.Text)
			return strings.EqualFold(name, def.Command) && (addressed == "" || strings.EqualFold(addressed, username))
		}
		predicates := make([]telegohandler.Predicate, 0, len(def.Predicates)+1)
		predicates = append(predicates, match)
		predicates = append(predicates, def.Predicates...)
		root.HandleMessage(def.Handler, predicates...)
	}
	return nil
}

// Menu returns native command descriptions in declaration order. An empty
// language selects default descriptions; missing translations fall back to
// those descriptions. Telegram accepts an ISO 639-1 language code or empty.
func (s Set) Menu(language string) ([]telego.BotCommand, error) {
	if language != "" && (len(language) != 2 || !lowercase(language[0]) || !lowercase(language[1])) {
		return nil, errors.New("command: invalid menu language")
	}
	if err := s.validateNames(); err != nil {
		return nil, err
	}
	if len(s) > 100 {
		return nil, errors.New("command: at most 100 menu entries")
	}
	menu := make([]telego.BotCommand, 0, len(s))
	for _, def := range s {
		description := def.Description
		if language != "" {
			if translated, ok := def.Translations[language]; ok {
				description = translated
			}
		}
		if !utf8.ValidString(description) || strings.TrimSpace(description) == "" || utf8.RuneCountInString(description) > 256 {
			return nil, fmt.Errorf("command: invalid description for %q", def.Command)
		}
		entry := def.BotCommand
		entry.Description = description
		menu = append(menu, entry)
	}
	return menu, nil
}

// Sync explicitly applies this menu to one native scope and language using
// Telego's compare-before-write helper. An empty set deletes that menu when
// necessary. This is a configuration operation, not authorization or routing.
func (s Set) Sync(ctx context.Context, bot *telego.Bot, scope telego.BotCommandScope, language string) error {
	if bot == nil {
		return errors.New("command: nil bot")
	}
	menu, err := s.Menu(language)
	if err != nil {
		return err
	}
	return telegoutil.SetMyCommands(ctx, bot, &telego.SetMyCommandsParams{Commands: menu, Scope: scope, LanguageCode: language})
}

func (s Set) validateNames() error {
	names := make(map[string]struct{}, len(s))
	for _, def := range s {
		name := def.Command
		if len(name) < 1 || len(name) > 32 {
			return fmt.Errorf("command: invalid name %q", name)
		}
		for i := range len(name) {
			c := name[i]
			if !lowercase(c) && (c < '0' || c > '9') && c != '_' {
				return fmt.Errorf("command: invalid name %q", name)
			}
		}
		if _, ok := names[name]; ok {
			return fmt.Errorf("command: duplicate name %q", name)
		}
		names[name] = struct{}{}
	}
	return nil
}

func lowercase(c byte) bool { return c >= 'a' && c <= 'z' }
