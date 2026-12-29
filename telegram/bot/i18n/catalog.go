// Package i18n resolves application-owned message catalogs for Telegram users.
package i18n

import (
	"errors"
	"fmt"
	"maps"
	"strings"
)

// Catalog is an immutable snapshot of message strings keyed by locale and
// application-defined key. It may be shared between concurrent handlers.
type Catalog struct {
	fallback string
	messages map[string]map[string]string
}

// New copies the supplied catalogs. Locale names are matched case
// insensitively; an underscore is equivalent to a hyphen. The fallback catalog
// must exist. Message formatting and plural rules are application concerns.
func New(fallback string, messages map[string]map[string]string) (*Catalog, error) {
	fallback = normalize(fallback)
	if fallback == "" {
		return nil, errors.New("i18n: empty fallback locale")
	}
	c := &Catalog{fallback: fallback, messages: make(map[string]map[string]string, len(messages))}
	for locale, entries := range messages {
		name := normalize(locale)
		if name == "" {
			return nil, errors.New("i18n: empty locale")
		}
		if _, exists := c.messages[name]; exists {
			return nil, fmt.Errorf("i18n: duplicate locale %q", name)
		}
		c.messages[name] = maps.Clone(entries)
	}
	if _, exists := c.messages[fallback]; !exists {
		return nil, errors.New("i18n: fallback catalog missing")
	}
	return c, nil
}

// Locale chooses the closest available catalog by checking the full locale,
// progressively shorter subtags, then the configured fallback.
func (c *Catalog) Locale(requested string) string {
	for locale := normalize(requested); locale != ""; locale = parent(locale) {
		if _, exists := c.messages[locale]; exists {
			return locale
		}
	}
	return c.fallback
}

// Lookup checks the requested locale and its parent catalogs for the key, then
// the fallback catalog. Missing keys are explicit; empty translations are valid.
func (c *Catalog) Lookup(requested, key string) (string, bool) {
	for locale := normalize(requested); locale != ""; locale = parent(locale) {
		if message, ok := c.messages[locale][key]; ok {
			return message, true
		}
	}
	message, ok := c.messages[c.fallback][key]
	return message, ok
}

func normalize(locale string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
}

func parent(locale string) string {
	i := strings.LastIndexByte(locale, '-')
	if i < 0 {
		return ""
	}
	return locale[:i]
}
