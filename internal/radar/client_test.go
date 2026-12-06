package radar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetriesOn429(t *testing.T) {
	var waited []time.Duration
	sleep = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	defer func() { sleep = defaultSleep }()

	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 2 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"请求过于频繁","retryAfter":7}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "").Health(context.Background()); err != nil {
		t.Fatalf("should succeed after retries: %v", err)
	}
	if len(waited) != 2 || waited[0] != 7*time.Second {
		t.Fatalf("waits = %v, want two of 7s", waited)
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	sleep = func(context.Context, time.Duration) error { return nil }
	defer func() { sleep = defaultSleep }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":"busy"}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "").Health(context.Background())
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusTooManyRequests {
		t.Fatalf("want a 429 APIError after giving up, got %v", err)
	}
}

func TestRetryAfterBounds(t *testing.T) {
	h := http.Header{}
	if d := retryAfter(h, nil); d != 10*time.Second {
		t.Errorf("default = %v", d)
	}
	h.Set("Retry-After", "600")
	if d := retryAfter(h, nil); d != 65*time.Second {
		t.Errorf("cap = %v", d)
	}
	if d := retryAfter(http.Header{}, []byte(`{"retryAfter":3}`)); d != 3*time.Second {
		t.Errorf("body = %v", d)
	}
}
