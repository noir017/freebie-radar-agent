// Package radar is a small client for the freebie-radar (资源雷达) HTTP API.
//
// Only the endpoints an agent needs are covered: listing and reading items,
// manual classification, item state (read / ignored / starred), block rules,
// sources and the taxonomy. Admin endpoints use "Authorization: Bearer <ADMIN_TOKEN>".
package radar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is returned (wrapped) for HTTP 404.
var ErrNotFound = errors.New("not found")

// ErrAuth is returned (wrapped) for HTTP 401/403.
var ErrAuth = errors.New("unauthorized")

// APIError carries the radar's {"error": "..."} message.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("radar HTTP %d: %s", e.Status, e.Message) }

func (e *APIError) Unwrap() error {
	switch e.Status {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrAuth
	}
	return nil
}

// Client talks to one radar instance.
type Client struct {
	base  string
	token string
	http  *http.Client
}

// New returns a client for base (e.g. http://127.0.0.1:8788). token may be empty.
func New(base, token string) *Client {
	return &Client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 30 * time.Second}}
}

// MaxRetries is how many times a request is retried after HTTP 429. The radar
// rate-limits per client IP (60 writes and 240 reads a minute by default), so
// several agents behind one address hit it during a large batch.
var MaxRetries = 4

// sleep waits for d or until ctx ends; replaced in tests.
var sleep = defaultSleep

func defaultSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = b
	}
	for attempt := 0; ; attempt++ {
		status, header, data, err := c.once(ctx, method, u, payload)
		if err != nil {
			return err
		}
		if status == http.StatusTooManyRequests && attempt < MaxRetries {
			if err := sleep(ctx, retryAfter(header, data)); err != nil {
				return err
			}
			continue
		}
		if status < 200 || status > 299 {
			var e struct {
				Error string `json:"error"`
			}
			msg := strings.TrimSpace(string(data))
			if json.Unmarshal(data, &e) == nil && e.Error != "" {
				msg = e.Error
			}
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return &APIError{Status: status, Message: msg}
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode %s %s: %w", method, path, err)
		}
		return nil
	}
}

func (c *Client) once(ctx context.Context, method, u string, payload []byte) (int, http.Header, []byte, error) {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	return resp.StatusCode, resp.Header, data, err
}

// retryAfter reads Retry-After (seconds) or the radar's {"retryAfter": n},
// defaulting to 10s and capped at 65s (the radar's windows are one minute).
func retryAfter(h http.Header, body []byte) time.Duration {
	secs := 0
	if v, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil {
		secs = v
	} else {
		var b struct {
			RetryAfter int `json:"retryAfter"`
		}
		if json.Unmarshal(body, &b) == nil {
			secs = b.RetryAfter
		}
	}
	switch {
	case secs <= 0:
		secs = 10
	case secs > 65:
		secs = 65
	}
	return time.Duration(secs) * time.Second
}

// Item is the subset of an item's fields fradar works with. Detail responses
// also carry Content and ManualClassification.
type Item struct {
	ID          int64           `json:"id"`
	SourceID    string          `json:"source_id"`
	URL         string          `json:"url"`
	Title       string          `json:"title"`
	Summary     string          `json:"summary"`
	Content     string          `json:"content,omitempty"`
	Author      string          `json:"author"`
	Kind        string          `json:"kind"`
	Category    string          `json:"category"`
	Obtain      string          `json:"obtain"`
	Price       *float64        `json:"price"`
	IsFree      flexBool        `json:"is_free"`
	Codes       []string        `json:"codes"`
	Tags        []string        `json:"tags"`
	Score       float64         `json:"score"`
	Status      string          `json:"status"`
	Starred     flexBool        `json:"starred"`
	Read        flexBool        `json:"read"`
	ReadAt      *string         `json:"read_at"`
	ExpiresAt   *string         `json:"expires_at"`
	PublishedAt *string         `json:"published_at"`
	FirstSeenAt *string         `json:"first_seen_at"`
	DupCount    int             `json:"dupCount"`
	Manual      json.RawMessage `json:"manualClassification,omitempty"`
}

// Processed reports whether the item has been marked read (fradar's "done").
func (it Item) Processed() bool { return bool(it.Read) || (it.ReadAt != nil && *it.ReadAt != "") }

// flexBool accepts true/false, 0/1 and null.
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	switch strings.TrimSpace(string(data)) {
	case "true", "1":
		*b = true
	default:
		*b = false
	}
	return nil
}

// ItemList is the /api/items response.
type ItemList struct {
	Total int    `json:"total"`
	Items []Item `json:"items"`
}

// ListItems calls GET /api/items with the given query.
func (c *Client) ListItems(ctx context.Context, q url.Values) (*ItemList, error) {
	var out ItemList
	return &out, c.do(ctx, http.MethodGet, "/api/items", q, nil, &out)
}

// GetItem calls GET /api/items/:id.
func (c *Client) GetItem(ctx context.Context, id int64) (*Item, error) {
	var out Item
	return &out, c.do(ctx, http.MethodGet, "/api/items/"+strconv.FormatInt(id, 10), nil, nil, &out)
}

// Classify sets a manual kind and/or category. A nil pointer keeps that field automatic.
func (c *Client) Classify(ctx context.Context, id int64, kind, category *string, note string) error {
	body := map[string]any{"kind": kind, "category": category}
	if note != "" {
		body["note"] = truncate(note, 200)
	}
	return c.do(ctx, http.MethodPatch, "/api/admin/items/"+strconv.FormatInt(id, 10)+"/classification", nil, body, nil)
}

// SetStarred toggles the star on one item.
func (c *Client) SetStarred(ctx context.Context, id int64, starred bool) error {
	return c.do(ctx, http.MethodPatch, "/api/items/"+strconv.FormatInt(id, 10), nil, map[string]any{"starred": starred}, nil)
}

// Batch runs read / unread / ignore / restore on many items, 200 at a time.
func (c *Client) Batch(ctx context.Context, ids []int64, action string) error {
	for start := 0; start < len(ids); start += 200 {
		end := min(start+200, len(ids))
		if err := c.do(ctx, http.MethodPost, "/api/items/batch", nil, map[string]any{"ids": ids[start:end], "action": action}, nil); err != nil {
			return err
		}
	}
	return nil
}

// Label is a taxonomy entry.
type Label struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Desc  string `json:"desc,omitempty"`
}

// Taxonomy lists the valid kinds, categories and obtain modes.
type Taxonomy struct {
	Kinds      []Label `json:"kinds"`
	Categories []Label `json:"categories"`
	Obtains    []Label `json:"obtains"`
}

// Taxonomy calls GET /api/taxonomy. The radar leaves "noise" out of the list
// (it is a filter result, not a channel), but it is a valid manual kind, so it
// is appended here.
func (c *Client) Taxonomy(ctx context.Context) (*Taxonomy, error) {
	var out Taxonomy
	if err := c.do(ctx, http.MethodGet, "/api/taxonomy", nil, nil, &out); err != nil {
		return nil, err
	}
	if !out.HasKind("noise") {
		out.Kinds = append(out.Kinds, Label{Key: "noise", Label: "噪音水帖"})
	}
	return &out, nil
}

// HasKind reports whether k is a valid kind.
func (t *Taxonomy) HasKind(k string) bool { return hasKey(t.Kinds, k) }

// HasCategory reports whether k is a valid category.
func (t *Taxonomy) HasCategory(k string) bool { return hasKey(t.Categories, k) }

func hasKey(ls []Label, k string) bool {
	for _, l := range ls {
		if l.Key == k {
			return true
		}
	}
	return false
}

// Source is the subset of a source's fields fradar reports.
type Source struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Enabled      bool    `json:"enabled"`
	LastRunAt    *string `json:"last_run_at"`
	LastStatus   *string `json:"last_status"`
	LastError    *string `json:"last_error"`
	IntervalSec  int     `json:"interval_sec"`
	Items        int     `json:"items"`
	LatestItemAt *string `json:"latest_item_at"`
}

// Sources calls GET /api/sources.
func (c *Client) Sources(ctx context.Context) ([]Source, error) {
	var out struct {
		Sources []Source `json:"sources"`
	}
	return out.Sources, c.do(ctx, http.MethodGet, "/api/sources", nil, nil, &out)
}

// BlockRule is a keyword or regex the radar filters out before review.
type BlockRule struct {
	ID        int64  `json:"id"`
	Pattern   string `json:"pattern"`
	Mode      string `json:"mode"`
	Scope     string `json:"scope"`
	Enabled   bool   `json:"enabled"`
	Hits      int    `json:"hits"`
	CreatedAt string `json:"created_at"`
}

// BlockRules calls GET /api/block-rules.
func (c *Client) BlockRules(ctx context.Context) ([]BlockRule, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/api/block-rules", nil, nil, &raw); err != nil {
		return nil, err
	}
	var rules []BlockRule
	if json.Unmarshal(raw, &rules) == nil {
		return rules, nil
	}
	var wrapped struct {
		Rules []BlockRule `json:"rules"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return nil, fmt.Errorf("decode block rules: %w", err)
	}
	return wrapped.Rules, nil
}

// AddBlockRule calls POST /api/block-rules. mode is "keyword" or "regex";
// scope is "all" or a source id.
func (c *Client) AddBlockRule(ctx context.Context, pattern, mode, scope string) error {
	return c.do(ctx, http.MethodPost, "/api/block-rules", nil, map[string]any{"pattern": pattern, "mode": mode, "scope": scope}, nil)
}

// Health calls GET /health.
func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/health", nil, nil, &out)
}

// AuthCheck calls GET /api/auth/check (isAdmin tells whether the token works).
func (c *Client) AuthCheck(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/auth/check", nil, nil, &out)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
