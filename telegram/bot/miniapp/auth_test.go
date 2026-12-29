package miniapp_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/notrodans/noxrail/telegram/bot/miniapp"
)

const (
	fixtureToken = "123456:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	// Generated independently with Python hmac/urllib, including UTF-8,
	// escaped delimiters, a 52-bit user ID and a newer signature field.
	fixtureData = "user=%7B%22id%22%3A4503599627370495%2C%22first_name%22%3A%22%D0%9F%D1%91%D1%82%D1%80+%26+%2B+%3D%22%2C%22username%22%3A%22example%22%2C%22language_code%22%3A%22ru%22%2C%22is_premium%22%3Atrue%7D&query_id=AA%2B+%3D+%26&auth_date=1760000000&start_param=store_page1&signature=test_signature&hash=33ffc2356aa7ea8bec95c1dc018ec3344145927cf63ef9aee3eb305349ce27ee"
)

var fixtureTime = time.Unix(1760000000, 0).UTC()

func TestVerify(t *testing.T) {
	got, err := miniapp.Verify(fixtureToken, fixtureData, fixtureTime.Add(5*time.Minute), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.User.ID != 4503599627370495 || got.User.FirstName != "Пётр & + =" || got.User.Username != "example" ||
		got.User.LanguageCode != "ru" || !got.User.IsPremium || got.QueryID != "AA+ = &" || got.StartParam != "store_page1" ||
		!got.AuthDate.Equal(fixtureTime) {
		t.Fatalf("incorrect identity: %+v", got)
	}

	// Equivalent key order and percent encoding must not affect verification.
	fields, err := url.ParseQuery(fixtureData)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := miniapp.Verify(fixtureToken, strings.ReplaceAll(fields.Encode(), "+", "%20"), fixtureTime, time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRejectsInvalidData(t *testing.T) {
	for _, tc := range []struct {
		name, token, data string
		now               time.Time
		maxAge            time.Duration
	}{
		{"wrong token", fixtureToken + "x", fixtureData, fixtureTime, time.Minute},
		{"empty token", "", fixtureData, fixtureTime, time.Minute},
		{"zero clock", fixtureToken, fixtureData, time.Time{}, time.Minute},
		{"zero age", fixtureToken, fixtureData, fixtureTime, 0},
		{"negative age", fixtureToken, fixtureData, fixtureTime, -time.Second},
		{"expired", fixtureToken, fixtureData, fixtureTime.Add(time.Minute + time.Nanosecond), time.Minute},
		{"future", fixtureToken, fixtureData, fixtureTime.Add(-time.Nanosecond), time.Minute},
		{"altered user", fixtureToken, strings.Replace(fixtureData, "4503599627370495", "100", 1), fixtureTime, time.Minute},
		{"altered signature field", fixtureToken, strings.Replace(fixtureData, "test_signature", "invalid", 1), fixtureTime, time.Minute},
		{"duplicate user", fixtureToken, fixtureData + "&%75ser=another", fixtureTime, time.Minute},
		{"duplicate hash", fixtureToken, fixtureData + "&hash=duplicate", fixtureTime, time.Minute},
		{"duplicate unknown", fixtureToken, fixtureData + "&foo=one&foo=two", fixtureTime, time.Minute},
		{"empty data", fixtureToken, "", fixtureTime, time.Minute},
		{"bad percent encoding", fixtureToken, fixtureData + "&x=%GG", fixtureTime, time.Minute},
		{"missing assignment", fixtureToken, fixtureData + "&key", fixtureTime, time.Minute},
		{"empty field", fixtureToken, fixtureData + "&", fixtureTime, time.Minute},
		{"missing hash", fixtureToken, "auth_date=1760000000", fixtureTime, time.Minute},
		{"short hash", fixtureToken, "hash=00", fixtureTime, time.Minute},
		{"bad hex", fixtureToken, "hash=" + strings.Repeat("z", 64), fixtureTime, time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			identity, err := miniapp.Verify(tc.token, tc.data, tc.now, tc.maxAge)
			if err == nil || identity.User.ID != 0 {
				t.Fatal("invalid data accepted")
			}
			if strings.Contains(err.Error(), fixtureToken) || strings.Contains(err.Error(), "test_signature") {
				t.Fatal("error exposes supplied data")
			}
		})
	}
}

func TestVerifyRejectsMalformedSignedFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(url.Values)
	}{
		{"missing user", func(v url.Values) { v.Del("user") }},
		{"invalid JSON", func(v url.Values) { v.Set("user", "{invalid private payload") }},
		{"missing user ID", func(v url.Values) { v.Set("user", `{"first_name":"Private"}`) }},
		{"null user", func(v url.Values) { v.Set("user", "null") }},
		{"negative user ID", func(v url.Values) { v.Set("user", `{"id":-42}`) }},
		{"oversized user ID", func(v url.Values) { v.Set("user", `{"id":4503599627370496}`) }},
		{"bot user", func(v url.Values) { v.Set("user", `{"id":42,"is_bot":true}`) }},
		{"missing auth_date", func(v url.Values) { v.Del("auth_date") }},
		{"malformed auth_date", func(v url.Values) { v.Set("auth_date", "private") }},
		{"zero auth_date", func(v url.Values) { v.Set("auth_date", "0") }},
		{"negative auth_date", func(v url.Values) { v.Set("auth_date", "-1") }},
		{"overflowing auth_date", func(v url.Values) { v.Set("auth_date", "9223372036854775808") }},
		{"extreme timestamp", func(v url.Values) { v.Set("auth_date", "9223372036854775807") }},
		{"empty key", func(v url.Values) { v.Set("", "nonempty") }},
		{"equals in key", func(v url.Values) { v.Set("x=y", "z") }},
		{"line feed in key", func(v url.Values) { v.Set("x\ny", "z") }},
		{"line feed in value", func(v url.Values) { v.Set("x", "y\nz") }},
		{"non UTF-8 key", func(v url.Values) { v.Set("\xff", "x") }},
		{"non UTF-8 value", func(v url.Values) { v.Set("x", "\xff") }},
		{"NUL in value", func(v url.Values) { v.Set("x", "a\x00b") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := url.Values{"auth_date": {"1760000000"}, "user": {`{"id":42,"first_name":"Fixture"}`}}
			tc.set(fields)
			identity, err := miniapp.Verify(fixtureToken, signed(fields), fixtureTime, time.Minute)
			if err == nil || identity.User.ID != 0 {
				t.Fatal("malformed signed data accepted")
			}
			if strings.Contains(err.Error(), "private") {
				t.Fatal("error exposes supplied data")
			}
		})
	}
}

func signed(fields url.Values) string {
	lines := make([]string, 0, len(fields))
	for key := range fields {
		lines = append(lines, key+"="+fields.Get(key))
	}
	slices.Sort(lines)
	key := hmac.New(sha256.New, []byte("WebAppData"))
	_, _ = key.Write([]byte(fixtureToken))
	hash := hmac.New(sha256.New, key.Sum(nil))
	_, _ = hash.Write([]byte(strings.Join(lines, "\n")))
	fields.Set("hash", hex.EncodeToString(hash.Sum(nil)))
	return fields.Encode()
}

func ExampleVerify() {
	// Receive initData as a raw string from the Mini App, not initDataUnsafe.
	identity, err := miniapp.Verify(fixtureToken, fixtureData, fixtureTime, 5*time.Minute)
	if err != nil {
		return
	}
	// Resolve the verified Telegram user in application storage. Apply the
	// application's authorization and replay policy before issuing a session.
	fmt.Println(identity.User.ID)
	// Output: 4503599627370495
}
