package telegram

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestNotifierReturnsErrorWithoutPanic(t *testing.T) {
	t.Parallel()

	t.Run("empty token", func(t *testing.T) {
		t.Parallel()

		notifier := NewNotifier("", "123456", &http.Client{})
		if err := notifier.Send("hello"); err == nil {
			t.Fatal("expected error for empty token, got nil")
		}
	})

	t.Run("network error on init", func(t *testing.T) {
		t.Parallel()

		client := &http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("connection refused")
			}),
		}

		notifier := NewNotifier("test-token", "123456", client)
		if err := notifier.Send("hello"); err == nil {
			t.Fatal("expected error when Telegram API is unreachable, got nil")
		}
	})

	t.Run("invalid chat ID", func(t *testing.T) {
		t.Parallel()

		notifier := NewNotifier("test-token", "not-a-number", &http.Client{})
		if err := notifier.Send("hello"); err == nil {
			t.Fatal("expected error for invalid chat ID, got nil")
		}
	})

	t.Run("send error after init succeeds", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		client := &http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				if calls.Add(1) == 1 {
					body := `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Test","username":"test_bot"}}`
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(body)),
						Header:     make(http.Header),
					}, nil
				}
				return nil, errors.New("send failed")
			}),
		}

		notifier := NewNotifier("test-token", "123456", client)
		if err := notifier.Send("hello"); err == nil {
			t.Fatal("expected error when Send fails, got nil")
		}
	})
}
