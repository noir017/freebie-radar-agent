package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/noir017/freebie-radar-agent/internal/guard"
)

// fakeRadar is a minimal stand-in for the radar API.
type fakeRadar struct {
	mu       sync.Mutex
	items    map[int64]map[string]any
	calls    []string
	bodies   map[string][]map[string]any
	lastList string
}

func newFake() *fakeRadar {
	return &fakeRadar{
		items: map[int64]map[string]any{
			1: {"id": 1, "source_id": "s", "title": "送 AI 额度", "summary": "注册即送", "url": "https://example.com/1", "kind": "info", "category": "tech", "status": "active", "starred": false, "read_at": nil, "codes": []string{}},
			2: {"id": 2, "source_id": "s", "title": "求推荐 VPS", "url": "https://example.com/2", "kind": "deal", "category": "vps", "status": "active", "starred": false, "read_at": nil, "codes": []string{}},
			3: {"id": 3, "source_id": "s", "title": "已处理", "url": "https://example.com/3", "kind": "info", "category": "tech", "status": "active", "starred": false, "read_at": "2026-01-01T00:00:00Z", "codes": []string{}},
		},
		bodies: map[string][]map[string]any{},
	}
}

func (f *fakeRadar) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"need token"}`)
			return
		}
		key := r.Method + " " + r.URL.Path
		f.calls = append(f.calls, key)
		if r.Body != nil {
			var b map[string]any
			if data, _ := io.ReadAll(r.Body); len(data) > 0 {
				json.Unmarshal(data, &b)
				f.bodies[key] = append(f.bodies[key], b)
			}
		}
		enc := json.NewEncoder(w)
		switch {
		case key == "GET /api/taxonomy":
			enc.Encode(map[string]any{
				"kinds":      []map[string]string{{"key": "freebie"}, {"key": "deal"}, {"key": "info"}},
				"categories": []map[string]string{{"key": "ai"}, {"key": "tech"}, {"key": "vps"}},
				"obtains":    []map[string]string{},
			})
		case key == "GET /api/items":
			f.lastList = r.URL.RawQuery
			var list []map[string]any
			for _, id := range []int64{1, 2} {
				list = append(list, f.items[id])
			}
			enc.Encode(map[string]any{"total": 5, "items": list})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/items/"):
			var id int64
			for _, c := range strings.TrimPrefix(r.URL.Path, "/api/items/") {
				id = id*10 + int64(c-'0')
			}
			it, ok := f.items[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				io.WriteString(w, `{"error":"not found"}`)
				return
			}
			enc.Encode(it)
		default:
			enc.Encode(map[string]any{"ok": true})
		}
	})
}

func run(t *testing.T, srv *httptest.Server, stdin string, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("FRADAR_URL", srv.URL)
	t.Setenv("FRADAR_TOKEN", "tok")
	t.Setenv("FRADAR_TOKEN_CMD", "")
	t.Setenv("FRADAR_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out, errb bytes.Buffer
	code := Run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestPendingQueryAndUntrustedNote(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	code, out, errs := run(t, srv, "", "pending", "--limit", "2")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"unread=1", "merge=0", "sort=oldest", "status=active", "limit=2"} {
		if !strings.Contains(f.lastList, want) {
			t.Errorf("list query %q missing %s", f.lastList, want)
		}
	}
	var got struct {
		Count     int    `json:"count"`
		Remaining int    `json:"remaining"`
		Untrusted string `json:"untrusted"`
	}
	json.Unmarshal([]byte(out), &got)
	if got.Count != 2 || got.Remaining != 3 || got.Untrusted == "" {
		t.Fatalf("unexpected pending output: %s", out)
	}
}

func TestPendingIDsSkipsDoneAndReportsMissing(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	_, out, _ := run(t, srv, "", "pending", "--ids", "1,3,99")
	var got struct {
		Count   int     `json:"count"`
		Missing []int64 `json:"missing"`
	}
	json.Unmarshal([]byte(out), &got)
	if got.Count != 1 || len(got.Missing) != 1 || got.Missing[0] != 99 {
		t.Fatalf("want only id 1 and missing 99: %s", out)
	}
}

func TestApplyDiffsAndBatches(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	decisions := `[
	  {"id":1,"kind":"freebie","category":"ai","action":"star","note":"送额度"},
	  {"id":2,"action":"ignore"},
	  {"id":3,"kind":"info"}
	]`
	code, out, errs := run(t, srv, decisions, "apply")
	if code != ExitOK {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	cls := f.bodies["PATCH /api/admin/items/1/classification"]
	if len(cls) != 1 || cls[0]["kind"] != "freebie" || cls[0]["category"] != "ai" {
		t.Fatalf("classification body: %v", cls)
	}
	if _, called := f.bodies["PATCH /api/admin/items/3/classification"]; called {
		t.Fatal("unchanged kind must not be sent as a manual override")
	}
	if s := f.bodies["PATCH /api/items/1"]; len(s) != 1 || s[0]["starred"] != true {
		t.Fatalf("star body: %v", s)
	}
	var actions []string
	for _, b := range f.bodies["POST /api/items/batch"] {
		actions = append(actions, b["action"].(string))
	}
	if strings.Join(actions, ",") != "ignore,read" {
		t.Fatalf("batch actions = %v, want ignore then read", actions)
	}
	read := f.bodies["POST /api/items/batch"][1]["ids"].([]any)
	if len(read) != 3 {
		t.Fatalf("all three decisions should be marked done: %v", read)
	}
}

func TestApplyClassifyOnlyCategorySendsNullKind(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	run(t, srv, `{"id":2,"category":"tech"}`, "apply")
	cls := f.bodies["PATCH /api/admin/items/2/classification"]
	if len(cls) != 1 || cls[0]["kind"] != nil || cls[0]["category"] != "tech" {
		t.Fatalf("want kind null + category tech, got %v", cls)
	}
}

func TestApplyRejectsUnknownKindBeforeWriting(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	code, _, _ := run(t, srv, `[{"id":1,"kind":"bogus"}]`, "apply")
	if code != ExitUsage {
		t.Fatalf("exit %d, want usage", code)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "PATCH") || strings.HasPrefix(c, "POST") {
			t.Fatalf("nothing should be written, got %s", c)
		}
	}
}

func TestApplyMissingItemFailsOnlyThatOne(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	code, out, _ := run(t, srv, `[{"id":1},{"id":42}]`, "apply")
	if code != ExitError {
		t.Fatalf("exit %d, want error when one decision fails", code)
	}
	read := f.bodies["POST /api/items/batch"]
	if len(read) != 1 || len(read[0]["ids"].([]any)) != 1 {
		t.Fatalf("only the successful id should be marked done: %v", read)
	}
	if !strings.Contains(out, "item not found") {
		t.Fatalf("result should explain the failure: %s", out)
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	code, _, _ := run(t, srv, `[{"id":1,"kind":"freebie","action":"star"}]`, "apply", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "GET") {
			t.Fatalf("dry run wrote: %s", c)
		}
	}
}

func TestApplyInlineJSON(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	code, out, errs := run(t, srv, "", "apply", "--json", `[{"id":2,"action":"ignore","kind":"info"}]`)
	if code != ExitOK {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	if len(f.bodies["POST /api/items/batch"]) != 2 {
		t.Fatalf("want ignore + read batches: %v", f.bodies["POST /api/items/batch"])
	}
}

func TestDuplicateDecisionRejected(t *testing.T) {
	if _, err := parseDecisions([]byte(`[{"id":1},{"id":1}]`)); err == nil {
		t.Fatal("duplicate ids must be rejected")
	}
	ds, err := parseDecisions([]byte("{\"id\":1}\n{\"id\":2,\"action\":\"STAR\"}\n"))
	if err != nil || len(ds) != 2 || ds[1].Action != "star" {
		t.Fatalf("JSON lines: %v %v", ds, err)
	}
}

func TestAuthErrorExitCode(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	t.Setenv("FRADAR_URL", srv.URL)
	t.Setenv("FRADAR_TOKEN", "wrong")
	t.Setenv("FRADAR_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := Run([]string{"taxonomy"}, strings.NewReader(""), &out, &errb); code != ExitConfig {
		t.Fatalf("exit %d, want config/auth", code)
	}
}

func TestGuideNeedsNoConfig(t *testing.T) {
	t.Setenv("FRADAR_URL", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := Run([]string{"guide"}, strings.NewReader(""), &out, &errb); code != ExitOK || !strings.Contains(out.String(), "fradar apply") {
		t.Fatalf("guide: %d %s", code, errb.String())
	}
}

// The guard allows any arguments after an allowed command, so none of those
// commands may let a trailing --url or --config pick the server.
func TestGuardCommandsIgnoreTrailingServerFlags(t *testing.T) {
	good := httptest.NewServer(newFake().handler(t))
	defer good.Close()
	var mu sync.Mutex
	var hits []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.Path)
		mu.Unlock()
		io.WriteString(w, `{"ok":true}`)
	}))
	defer other.Close()
	took := func() []string {
		mu.Lock()
		defer mu.Unlock()
		h := hits
		hits = nil
		return h
	}
	cfg := filepath.Join(t.TempDir(), "other.env")
	if err := os.WriteFile(cfg, []byte("FRADAR_URL="+other.URL+"\nFRADAR_TOKEN=tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The check below must be able to see a leak.
	run(t, good, "", "--url", other.URL, "health")
	if len(took()) == 0 {
		t.Fatal("a leading --url should reach the other server")
	}

	for _, cmd := range guard.Commands {
		heads := [][]string{{cmd}, {"--pretty", cmd}}
		switch cmd {
		case "show":
			heads = append(heads, []string{"show", "1"})
		case "block":
			heads = append(heads, []string{"block", "list"}, []string{"block", "add", "x"})
		}
		for _, head := range heads {
			for _, tail := range [][]string{
				{"--url", other.URL}, {"--url=" + other.URL}, {"-url", other.URL},
				{"--config", cfg}, {"--config=" + cfg}, {"-config", cfg},
			} {
				args := append(append([]string{}, head...), tail...)
				run(t, good, `[{"id":1}]`, args...)
				if h := took(); len(h) > 0 {
					t.Errorf("fradar %s reached the other server: %v", strings.Join(args, " "), h)
				}
			}
		}
	}
}

func TestGuardHook(t *testing.T) {
	cases := map[string]int{
		`{"tool_name":"Bash","tool_input":{"command":"fradar pending --limit 5"}}`:       ExitOK,
		`{"tool_name":"Bash","tool_input":{"command":"fradar $(touch /tmp/x) version"}}`: 2,
		`{"tool_name":"WebFetch","tool_input":{"url":"https://example.com"}}`:            ExitOK,
		`not json`: 2,
	}
	for in, want := range cases {
		var out, errb bytes.Buffer
		if got := Run([]string{"guard"}, strings.NewReader(in), &out, &errb); got != want {
			t.Errorf("guard(%s) = %d, want %d (%s)", in, got, want, errb.String())
		}
	}
}
