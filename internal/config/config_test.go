package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func clearEnv(t *testing.T) {
	for _, k := range []string{EnvURL, EnvToken, EnvTokenCmd, EnvConfig} {
		t.Setenv(k, "")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func writeFile(t *testing.T, body string, mode os.FileMode) string {
	p := filepath.Join(t.TempDir(), "config.env")
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrecedenceFlagEnvFile(t *testing.T) {
	clearEnv(t)
	p := writeFile(t, "# comment\nexport FRADAR_URL=\"http://file.example.com:8788/\"\nFRADAR_TOKEN=from-file\n", 0o600)
	t.Setenv(EnvConfig, p)

	cfg, err := Load(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.URL != "http://file.example.com:8788" || cfg.Token != "from-file" {
		t.Fatalf("file values not used: %+v", cfg)
	}

	t.Setenv(EnvURL, "https://env.example.com")
	cfg, _ = Load(Config{})
	if cfg.URL != "https://env.example.com" {
		t.Fatalf("env should beat file: %s", cfg.URL)
	}

	cfg, _ = Load(Config{URL: "http://flag.example.com"})
	if cfg.URL != "http://flag.example.com" {
		t.Fatalf("flag should beat env: %s", cfg.URL)
	}
}

func TestTokenFileMustBePrivate(t *testing.T) {
	clearEnv(t)
	p := writeFile(t, "FRADAR_URL=http://x.example.com\nFRADAR_TOKEN=secret\n", 0o644)
	t.Setenv(EnvConfig, p)
	if _, err := Load(Config{}); !errors.Is(err, ErrConfig) {
		t.Fatalf("want ErrConfig for a world-readable token file, got %v", err)
	}
}

func TestTokenCmd(t *testing.T) {
	clearEnv(t)
	t.Setenv(EnvURL, "http://x.example.com")
	t.Setenv(EnvTokenCmd, "printf ' tok \\n'")
	cfg, err := Load(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "tok" {
		t.Fatalf("token cmd output not trimmed: %q", cfg.Token)
	}
}

func TestMissingOrBadURL(t *testing.T) {
	clearEnv(t)
	if _, err := Load(Config{}); !errors.Is(err, ErrConfig) {
		t.Fatalf("missing URL: want ErrConfig, got %v", err)
	}
	if _, err := Load(Config{URL: "ftp://x"}); !errors.Is(err, ErrConfig) {
		t.Fatalf("bad scheme: want ErrConfig, got %v", err)
	}
}

func TestExplicitMissingFileIsError(t *testing.T) {
	clearEnv(t)
	t.Setenv(EnvConfig, filepath.Join(t.TempDir(), "nope.env"))
	if _, err := Load(Config{URL: "http://x.example.com"}); !errors.Is(err, ErrConfig) {
		t.Fatalf("want ErrConfig for a named but missing file, got %v", err)
	}
}
