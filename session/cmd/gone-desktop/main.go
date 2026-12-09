// Command gone-desktop starts a session. It lives under session/cmd so the
// whole desktop remains inside the module paths owned by this component.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"gone-desktop/config"
	"gone-desktop/session"
)

// version is overridden by the Makefile with -ldflags at build time.
var version = "0.1.2.3"

func main() {
	var (
		configPath     = flag.String("config", "", "path to config.json (default: $XDG_CONFIG_HOME/gone-desktop/config.json)")
		configPathOnly = flag.Bool("config-path", false, "print the config file location and exit")
		initConfig     = flag.Bool("init", false, "write a default config file and exit")
		dumpConfig     = flag.Bool("dump-config", false, "print the effective configuration as JSON and exit")
		showVersion    = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("gone-desktop %s\n", version)
		return
	}
	path := *configPath
	if path == "" {
		path = config.Path()
	}
	if *configPathOnly {
		fmt.Println(path)
		return
	}
	if *initConfig {
		if err := config.SaveFile(path, config.Default()); err != nil {
			fail(err)
		}
		fmt.Printf("wrote %s\n", path)
		return
	}

	cfg, err := load(path)
	if err != nil {
		fail(err)
	}
	if *dumpConfig {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			fail(err)
		}
		fmt.Println(string(data))
		return
	}

	s, err := session.New(cfg)
	if err != nil {
		fail(err)
	}
	if err := s.Run(); err != nil {
		fail(err)
	}
}

func load(path string) (*config.Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return config.Default(), nil
	}
	return config.LoadFile(path)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gone-desktop:", err)
	os.Exit(1)
}
