// Package miniapp verifies Telegram Mini App launch data on a bot's backend.
package miniapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mymmrac/telego"
)

// Identity is the verified user and launch context. Launch parameters do not
// confer application permissions; the application owns authorization and
// session issuance.
type Identity struct {
	User       telego.User
	AuthDate   time.Time
	QueryID    string
	StartParam string
}

// Verify authenticates raw Telegram.WebApp.initData with the bot's token and
// checks auth_date against the supplied clock. The maximum age must be
// positive; future timestamps are rejected. It requires a user, so launches
// without user data cannot authenticate a user.
//
// This verifies integrity and freshness, not one-time use. An application
// must enforce its replay policy when issuing sessions or accepting actions.
// Limit request size at the HTTP boundary. Errors never contain credentials
// or supplied launch data.
func Verify(botToken, initData string, now time.Time, maxAge time.Duration) (Identity, error) {
	if botToken == "" || now.IsZero() || maxAge <= 0 {
		return Identity{}, errors.New("miniapp: invalid verifier configuration")
	}

	// ParseQuery normally accepts missing assignments and empty fields.
	// Reject them, as well as duplicate and ambiguously delimited fields,
	// before testing the signature.
	for _, field := range strings.Split(initData, "&") {
		if _, _, ok := strings.Cut(field, "="); !ok {
			return Identity{}, errors.New("miniapp: malformed launch data")
		}
	}
	fields, err := url.ParseQuery(initData)
	if err != nil {
		return Identity{}, errors.New("miniapp: malformed launch data")
	}
	keys := make([]string, 0, len(fields))
	for key, values := range fields {
		if key == "" || len(values) != 1 || !utf8.ValidString(key) || strings.ContainsAny(key, "=\r\n\x00") ||
			!utf8.ValidString(values[0]) || strings.ContainsAny(values[0], "\r\n\x00") {
			return Identity{}, errors.New("miniapp: malformed launch data")
		}
		if key != "hash" {
			keys = append(keys, key)
		}
	}
	hash, err := hex.DecodeString(fields.Get("hash"))
	if err != nil || len(hash) != sha256.Size {
		return Identity{}, errors.New("miniapp: invalid signature")
	}

	// Telegram defines a sorted, line-delimited string of decoded fields.
	// Telego v1.14.0 compares hexadecimal strings with ordinary equality;
	// compare the HMAC in constant time instead.
	slices.Sort(keys)
	check := make([]string, 0, len(keys))
	for _, key := range keys {
		check = append(check, key+"="+fields.Get(key))
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	_, _ = secret.Write([]byte(botToken))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	_, _ = mac.Write([]byte(strings.Join(check, "\n")))
	if !hmac.Equal(hash, mac.Sum(nil)) {
		return Identity{}, errors.New("miniapp: invalid signature")
	}

	seconds, err := strconv.ParseInt(fields.Get("auth_date"), 10, 64)
	if err != nil || seconds <= 0 {
		return Identity{}, errors.New("miniapp: invalid auth_date")
	}
	authDate := time.Unix(seconds, 0).UTC()
	if authDate.After(now) || authDate.Before(now.Add(-maxAge)) {
		return Identity{}, errors.New("miniapp: launch data outside validity window")
	}

	var user telego.User
	if err := json.Unmarshal([]byte(fields.Get("user")), &user); err != nil || user.ID <= 0 || user.ID >= 1<<52 || user.IsBot {
		return Identity{}, errors.New("miniapp: invalid user")
	}
	return Identity{
		User: user, AuthDate: authDate,
		QueryID: fields.Get("query_id"), StartParam: fields.Get("start_param"),
	}, nil
}
