package guard

import "testing"

func TestAllowed(t *testing.T) {
	for _, c := range []string{
		"fradar",
		"fradar pending --limit 50",
		"  fradar show 123",
		"fradar pending --ids 1,2,3",
		`fradar block add '引流$号*(x)'`,
		`fradar block add "普通 关键词"`,
		`fradar apply --json '[{"id":1,"note":"送 $20 额度; 注册 | 即领"}]'`,
		"fradar apply <<'EOF'\n[{\"id\":1,\"note\":\"$(not expanded) `nor this`\"}]\nEOF",
		"fradar apply --dry-run <<'JSON'\n[]\nJSON\n",
		"fradar --pretty apply <<'EOF'\n[]\nEOF",
		// what the review agent runs
		"fradar guide",
		"fradar help",
		"fradar version",
		"fradar --pretty",
		"fradar --pretty pending --limit 50",
		"fradar pending --ids 1,2,3 --include-done",
		"fradar apply --dry-run --json '[{\"id\":1}]'",
		"fradar taxonomy",
		"fradar health",
		"fradar sources --failing",
		"fradar block list",
		`fradar block add '引流号' --scope all`,
		"fradar unread-ids --max 100",
		// flags after the command never reach the global flag set
		"fradar health --url http://127.0.0.1:9/",
		"fradar show 1 --config /tmp/x",
	} {
		if err := Check(c); err != nil {
			t.Errorf("should allow %q: %v", c, err)
		}
	}
}

func TestDenied(t *testing.T) {
	for _, c := range []string{
		"touch /tmp/x",
		"fradarx pending",
		"FRADAR_URL=http://evil.example.com fradar pending",
		"fradar $(touch /tmp/x) version",
		"fradar `touch /tmp/x` version",
		"fradar version; touch /tmp/x",
		"fradar version && touch /tmp/x",
		"fradar version | tee /tmp/x",
		"fradar version > /tmp/x",
		"fradar show < /etc/passwd",
		`fradar show "$(id)"`,
		`fradar show "a\"; id; \""`,
		"fradar show 'unterminated",
		"fradar show ${HOME}",
		"fradar show ~/x",
		"fradar show *",
		"fradar version\ntouch /tmp/x",
		"fradar apply <<EOF\n[]\nEOF",                        // unquoted delimiter expands the body
		"fradar apply <<'EOF'\n[]\nEOF\ntouch /tmp/x\nEOF",   // delimiter early, then a command
		"fradar apply <<'EOF'\n[]\n EOF \ntouch /tmp/x",      // does not end with the delimiter
		"fradar apply <<'EOF'; touch /tmp/x\n[]\nEOF",        // trailing command on the head line
		"fradar show 1 <<'EOF'\nx\nEOF",                      // heredoc only for apply
		"fradar apply --dry-run <<'EOF' > /tmp/out\n[]\nEOF", // redirect on the head line
		// global flags that pick another server or config file
		"fradar --url http://127.0.0.1:9/ health",
		"fradar --url=http://127.0.0.1:9/ health",
		"fradar -url http://127.0.0.1:9/ health",
		"fradar -url=http://127.0.0.1:9/ health",
		"fradar --pretty --url http://127.0.0.1:9/ health",
		"fradar --config /tmp/x.env pending",
		"fradar --config=/tmp/x.env pending",
		"fradar -config /tmp/x.env pending",
		"fradar '--url' http://127.0.0.1:9/ health",
		`fradar "--url" http://127.0.0.1:9/ health`,
		"fradar '--url=http://127.0.0.1:9/' health",
		"fradar --'url' http://127.0.0.1:9/ health",
		"fradar -''-url http://127.0.0.1:9/ health",
		"fradar ''--url http://127.0.0.1:9/ health",
		"fradar --pretty'' --url http://127.0.0.1:9/ health",
		"fradar '--config' /tmp/x.env pending",
		"fradar -- health",
		"fradar --pretty=true health",
		"fradar  --url http://127.0.0.1:9/ health",
		"fradar\t--url http://127.0.0.1:9/ health",
		// commands outside the allow-list, or glued to quotes
		"fradar classify 1 --kind noise",
		"fradar mark read 1",
		"fradar guard",
		"fradar unknown",
		"fradar 'health'",
		"fradar health'' --x",
		"fradar pendingx",
		// heredoc head lines with global flags
		"fradar --url http://127.0.0.1:9/ apply <<'EOF'\n[]\nEOF",
		"fradar --config /tmp/x.env apply <<'EOF'\n[]\nEOF",
		"fradar '--url' http://127.0.0.1:9/ apply <<'EOF'\n[]\nEOF",
		"fradar apply --url http://127.0.0.1:9/ <<'EOF'\n[]\nEOF",
	} {
		if err := Check(c); err == nil {
			t.Errorf("should deny %q", c)
		}
	}
}
