package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dihedron/sidera/pkg/metadata"
)

func TestEnvPrefix(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/sidera": "SIDERA",
		"sidera.exe":      "SIDERA",
		"my-app":          "MY_APP",
	}
	if runtime.GOOS == "windows" {
		cases[`C:\bin\sidera.exe`] = "SIDERA"
	}
	for in, want := range cases {
		if got := envPrefix(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// setup reads the level, the stream, the .env file and the profiles from the
// environment, and cleanup writes the profiles
func TestSetup(t *testing.T) {
	t.Chdir(t.TempDir())
	was, prev := os.Args, slog.Default()
	t.Cleanup(func() { os.Args = was; slog.SetDefault(prev); cpuprof, memprof = nil, nil })
	os.Args = []string{"sidera"}

	env := filepath.Join(t.TempDir(), "test.env")
	if err := os.WriteFile(env, []byte("SIDERA_FROM_DOTENV=yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dotenv := metadata.DotEnvVarName
	t.Cleanup(func() { metadata.DotEnvVarName = dotenv })
	metadata.DotEnvVarName = "SIDERA_DOTENV"
	t.Setenv("SIDERA_DOTENV", env)
	t.Setenv("SIDERA_FROM_DOTENV", "")
	if err := os.Unsetenv("SIDERA_FROM_DOTENV"); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		level, stream string
		want          slog.Level
	}{
		{"debug", "stderr", slog.LevelDebug},
		{"info", "stdout", slog.LevelInfo},
		{"warn", "file", slog.LevelWarn},
		{"error", "", slog.LevelError},
		{"off", "", LevelNone},
		{"nonsense", "nonsense", LevelNone},
	} {
		if c.stream == "file" && runtime.GOOS == "windows" {
			continue // the log file stays open, and Windows would not remove the test's directory
		}
		t.Setenv("SIDERA_LOG_LEVEL", c.level)
		t.Setenv("SIDERA_LOG_STREAM", c.stream)
		setup()
		ctx := context.Background()
		if !slog.Default().Enabled(ctx, c.want) || c.want > slog.LevelDebug && slog.Default().Enabled(ctx, c.want-1) {
			t.Errorf("%s: the logger is not at %v", c.level, c.want)
		}
	}
	if os.Getenv("SIDERA_FROM_DOTENV") != "yes" {
		t.Error("the .env file was not loaded")
	}
	if logs, _ := filepath.Glob("sidera-*.log"); runtime.GOOS != "windows" {
		if len(logs) != 1 {
			t.Errorf("the log file: %v", logs)
		} else if st, err := os.Stat(logs[0]); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("log file mode: %v, %v", st, err)
		}
	}

	// profiles: written by cleanup; a path that cannot be created is logged, not fatal
	t.Setenv("SIDERA_CPU_PROFILE", "cpu.prof")
	t.Setenv("SIDERA_MEM_PROFILE", "mem.prof")
	setup()
	cleanup()
	for _, f := range []string{"cpu.prof", "mem.prof"} {
		st, err := os.Stat(f)
		if err != nil || st.Size() == 0 {
			t.Errorf("%s: %v", f, err)
		} else if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
			t.Errorf("%s mode: %o, want 600", f, st.Mode().Perm())
		}
	}
	cpuprof, memprof = nil, nil
	t.Setenv("SIDERA_CPU_PROFILE", filepath.Join("no", "such", "dir", "cpu.prof"))
	t.Setenv("SIDERA_MEM_PROFILE", filepath.Join("no", "such", "dir", "mem.prof"))
	setup()
	if cpuprof != nil || memprof != nil {
		t.Error("a profile was opened at a path that cannot exist")
	}
	cleanup()
}
