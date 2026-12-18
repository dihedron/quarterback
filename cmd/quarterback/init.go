package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"

	"github.com/dihedron/quarterback/pkg/metadata"
	"github.com/joho/godotenv"
)

var (
	cpuprof *os.File
	memprof *os.File
)

func init() {
	setup()
}

// LevelNone is above every level: nothing is logged.
const LevelNone = slog.Level(1000)

// setup configures the default logger and, when asked, the CPU and memory
// profiles, from the environment variables named after the binary; init
// calls it, and tests call it again with other variables.
func setup() {
	options := &slog.HandlerOptions{
		Level:     LevelNone,
		AddSource: true,
	}

	// load .env file if specified and present
	if dotenv, ok := os.LookupEnv(metadata.DotEnvVarName); ok {
		slog.Info("loading .env file", "path", dotenv)
		if err := godotenv.Load(dotenv); err != nil {
			slog.Error("error loading .env file", "error", err)
		}
		slog.Info("successfully loaded .env file", "path", dotenv)
	}

	// given the binary name "my-app", the environment variables are
	// "MY_APP_LOG_LEVEL", "MY_APP_LOG_STREAM" and so on
	prefix := envPrefix(os.Args[0])

	// get log level from environment variable
	level, ok := os.LookupEnv(prefix + "_LOG_LEVEL")
	if ok {
		switch strings.ToLower(level) {
		case "debug", "dbg", "d", "trace", "trc", "t":
			options.Level = slog.LevelDebug
		case "informational", "info", "inf", "i":
			options.Level = slog.LevelInfo
		case "warning", "warn", "wrn", "w":
			options.Level = slog.LevelWarn
		case "error", "err", "e", "fatal", "ftl", "f":
			options.Level = slog.LevelError
		case "off", "none", "null", "nil", "no", "n":
			options.Level = LevelNone
		}
	}

	// get the name of the file to log to from environment variable where, given
	// the binary name "my-app", the environment variable is "MY_APP_LOG_STREAM"
	var writer io.Writer = os.Stderr
	stream, ok := os.LookupEnv(prefix + "_LOG_STREAM")
	if ok {
		switch strings.ToLower(stream) {
		case "stderr", "error", "err", "e":
			writer = os.Stderr
		case "stdout", "output", "out", "o":
			writer = os.Stdout
		case "file":
			filename := fmt.Sprintf("%s-%d.log", filepath.Base(os.Args[0]), os.Getpid())
			var err error
			writer, err = os.Create(filepath.Clean(filename))
			if err != nil {
				writer = os.Stderr
			}
		}
	}

	// initialise the logger
	handler := slog.NewTextHandler(writer, options)
	slog.SetDefault(slog.New(handler))

	// check if CPU profiling should be enabled
	filename, ok := os.LookupEnv(prefix + "_CPU_PROFILE")
	if ok && filename != "" {
		if f, err := os.Create(filepath.Clean(filename)); err != nil { //nolint:gosec // the path is the user's own environment variable
			slog.Error("could not create CPU profile", "error", err)
		} else if err := pprof.StartCPUProfile(f); err != nil {
			slog.Error("could not start CPU profile", "error", err)
			_ = f.Close()
		} else {
			cpuprof = f
		}
	}

	// check if memory profiling should be enabled
	filename, ok = os.LookupEnv(prefix + "_MEM_PROFILE")
	if ok && filename != "" {
		if f, err := os.Create(filepath.Clean(filename)); err != nil { //nolint:gosec // the path is the user's own environment variable
			slog.Error("could not create memory profile", "error", err)
		} else {
			memprof = f
		}
	}
}

func cleanup() {
	if cpuprof != nil {
		pprof.StopCPUProfile()
		if err := cpuprof.Close(); err != nil {
			slog.Error("could not write CPU profile", "error", err)
		}
	}
	if memprof != nil {
		runtime.GC() // get up-to-date statistics
		if err := pprof.WriteHeapProfile(memprof); err != nil {
			slog.Error("could not write memory profile", "error", err)
		}
		if err := memprof.Close(); err != nil {
			slog.Error("could not write memory profile", "error", err)
		}
	}
}

// envPrefix gives the prefix of the environment variables for the program at
// path: its name without directory and ".exe", upper case, "-" as "_".
func envPrefix(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), ".exe")
	return strings.ReplaceAll(strings.ToUpper(name), "-", "_")
}
