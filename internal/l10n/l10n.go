// Package l10n names what the engine and syncer tell the user. Each
// message is a key in internal/app/locales, which the app shows in the
// chosen language. Code below the app holds no user-visible text.
package l10n

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
)

// Message is saved in task state and translated by the app. N fills the
// {count} of a message that has one. A Message is also an error that
// errors.Is matches by key. Its Error text is English, for logs.
type Message struct {
	Key string
	N   int `json:",omitempty"`
}

// english holds the key of every message New made, with its log text.
var english = map[string]string{}

// New registers a message. Call it only to initialize a package variable,
// so that Keys lists every message before main runs.
func New(key, text string) Message {
	if _, ok := english[key]; ok || key == "" {
		panic("l10n: key registered twice: " + key)
	}
	english[key] = text
	return Message{Key: key}
}

// Keys returns the key of every registered message, sorted.
func Keys() []string { return slices.Sorted(maps.Keys(english)) }

// Known reports whether New registered m's key. A message read from an
// old task file may hold text instead.
func (m Message) Known() bool {
	_, ok := english[m.Key]
	return ok
}

func (m Message) Error() string { return english[m.Key] }

// Count returns m with n for its {count}.
func (m Message) Count(n int) Message {
	m.N = n
	return m
}

// UnmarshalJSON also reads a string, as task files saved before 2026-12
// hold the message text. The text becomes the Key, which is not Known.
func (m *Message) UnmarshalJSON(b []byte) error {
	var text string
	if json.Unmarshal(b, &text) == nil {
		*m = Message{Key: text}
		return nil
	}
	type plain Message
	return json.Unmarshal(b, (*plain)(m))
}

// Messages for errors from outside Vela. Their text can hold paths or
// request details, so it is never shown.
var (
	Failed  = New("rcloneError", "rclone failed; check the connection, permissions and free space")
	Denied  = New("permissionDenied", "permission denied")
	Timeout = New("timeout", "timed out")
)

// Of returns the message that tells the user about err.
func Of(err error) Message {
	var m Message
	switch {
	case err == nil:
		return Message{}
	case errors.As(err, &m):
		return m
	case errors.Is(err, os.ErrPermission):
		return Denied
	case errors.Is(err, context.DeadlineExceeded):
		return Timeout
	}
	return Failed
}
