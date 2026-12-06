// Package config resolves fradar settings from flags, the environment and the
// config file, in that order of precedence.
package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Environment variables read by Load.
const (
	EnvURL      = "FRADAR_URL"
	EnvToken    = "FRADAR_TOKEN"
	EnvTokenCmd = "FRADAR_TOKEN_CMD"
	EnvConfig   = "FRADAR_CONFIG"
)

// ErrConfig marks a problem with the settings themselves (exit code 3).
var ErrConfig = errors.New("config")

// Config is everything the client needs. Nothing here defaults to a real server.
type Config struct {
	URL      string // FRADAR_URL, e.g. http://127.0.0.1:8788
	Token    string // FRADAR_TOKEN: the instance's ADMIN_TOKEN
	TokenCmd string // FRADAR_TOKEN_CMD: run with sh -c, trimmed stdout is the token
	File     string // FRADAR_CONFIG, default $XDG_CONFIG_HOME/fradar/config.env
}

// DefaultFile is where Load looks when neither a flag nor FRADAR_CONFIG names a file.
func DefaultFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "fradar", "config.env")
}

// Load fills a Config from the environment and the config file. Fields already
// set in base (from flags) win.
func Load(base Config) (Config, error) {
	cfg := base
	fill(&cfg.URL, os.Getenv(EnvURL))
	fill(&cfg.Token, os.Getenv(EnvToken))
	fill(&cfg.TokenCmd, os.Getenv(EnvTokenCmd))
	fill(&cfg.File, os.Getenv(EnvConfig))
	explicit := cfg.File != ""
	fill(&cfg.File, DefaultFile())

	if cfg.File != "" {
		vals, err := readFile(cfg.File)
		switch {
		case errors.Is(err, fs.ErrNotExist) && !explicit:
		case err != nil:
			return cfg, fmt.Errorf("%w: %v", ErrConfig, err)
		default:
			fill(&cfg.URL, vals[EnvURL])
			fill(&cfg.Token, vals[EnvToken])
			fill(&cfg.TokenCmd, vals[EnvTokenCmd])
		}
	}

	if cfg.URL == "" {
		return cfg, fmt.Errorf("%w: radar URL not set: export %s or put it in %s", ErrConfig, EnvURL, cfg.File)
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return cfg, fmt.Errorf("%w: %s must be an http(s) URL", ErrConfig, EnvURL)
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")

	if cfg.Token == "" && cfg.TokenCmd != "" {
		out, err := exec.Command("sh", "-c", cfg.TokenCmd).Output()
		if err != nil {
			return cfg, fmt.Errorf("%w: %s failed: %v", ErrConfig, EnvTokenCmd, err)
		}
		cfg.Token = strings.TrimSpace(string(out))
		if cfg.Token == "" {
			return cfg, fmt.Errorf("%w: %s printed nothing", ErrConfig, EnvTokenCmd)
		}
	}
	return cfg, nil
}

func fill(dst *string, v string) {
	if *dst == "" {
		*dst = strings.TrimSpace(v)
	}
}

// readFile parses KEY=VALUE lines (shell env style). A file holding a token
// must not be readable by group or others.
func readFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	vals := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%s:%d: expected KEY=VALUE", path, n)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		vals[strings.TrimSpace(k)] = v
	}
	if vals[EnvToken] != "" {
		if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("%s holds %s but is readable by others (chmod 600)", path, EnvToken)
		}
	}
	return vals, sc.Err()
}
