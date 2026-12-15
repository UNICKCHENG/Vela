package l10n

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

var stopped = New("testStopped", "stopped")

func TestOf(t *testing.T) {
	for err, want := range map[error]Message{
		nil:                                  {},
		stopped:                              stopped,
		fmt.Errorf("run: %w", stopped):       stopped,
		&fs.PathError{Err: fs.ErrPermission}: Denied,
		context.DeadlineExceeded:             Timeout,
		errors.New("open /Users/me/x: no space left on device"): Failed,
	} {
		if got := Of(err); got != want {
			t.Errorf("Of(%v) = %v, want %v", err, got, want)
		}
	}
	if !errors.Is(fmt.Errorf("run: %w", stopped), stopped) || errors.Is(stopped, Failed) {
		t.Error("errors.Is does not match by key")
	}
}

func TestJSON(t *testing.T) {
	for _, m := range []Message{{}, stopped, stopped.Count(3)} {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var got Message
		if err = json.Unmarshal(b, &got); err != nil || got != m {
			t.Errorf("%s read back as %v, %v", b, got, err)
		}
	}
}
