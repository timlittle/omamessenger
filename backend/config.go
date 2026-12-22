package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
)

// helperVersion is this helper's release. It must match the helper-version
// file, which the installer uses to download the matching release.
const helperVersion = "0.3.10" // x-release-please-version

// config is the helper's command-line configuration.
type config struct {
	dataDir      string
	dbPath       string
	downloadsDir string
	version      bool
}

// resolveConfig parses the command line, filling in the data directory from
// the XDG base directory rules when it is not given.
func resolveConfig(args []string, env func(string) string) (config, error) {
	var cfg config

	fs := flag.NewFlagSet("oma-messenger-service", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.dataDir, "data-dir", "", "data directory")
	fs.StringVar(&cfg.dbPath, "db", "", "database file, overriding the data directory")
	fs.BoolVar(&cfg.version, "version", false, "print the helper version and exit")

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	if fs.NArg() != 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}

	return withPaths(cfg, env)
}

// withPaths fills in the data directory, database file and the user's
// downloads directory (media.save's destination), each only when not
// already given. downloadsDir is left empty, rather than erroring, when
// HOME is unset: a caller that gave its own data-dir and db still works
// without one, and SaveMedia itself reports the missing directory only
// if media.save is actually used.
func withPaths(cfg config, env func(string) string) (config, error) {
	if cfg.dataDir == "" {
		base := env("XDG_DATA_HOME")
		if base == "" && env("HOME") == "" {
			return config{}, errors.New("HOME or XDG_DATA_HOME must be set")
		}

		if base == "" {
			base = filepath.Join(env("HOME"), ".local", "share")
		}

		cfg.dataDir = filepath.Join(base, "omamessenger")
	}

	if cfg.dbPath == "" {
		cfg.dbPath = filepath.Join(cfg.dataDir, "messages.db")
	}

	if cfg.downloadsDir == "" && env("HOME") != "" {
		cfg.downloadsDir = filepath.Join(env("HOME"), "Downloads")
	}

	return cfg, nil
}

// keysConfigPath returns where keys.conf lives, following the same
// XDG rule the UI's own ui/lib/KeyBindings.js configPath uses:
// XDG_CONFIG_HOME when set, otherwise HOME's own .config. Empty when
// neither is set, in which case OpenFile's allow-list simply never
// matches it, the same as any other unset root.
func keysConfigPath(env func(string) string) string {
	base := env("XDG_CONFIG_HOME")
	if base == "" {
		if env("HOME") == "" {
			return ""
		}

		base = filepath.Join(env("HOME"), ".config")
	}

	return filepath.Join(base, "omamessenger", "keys.conf")
}
