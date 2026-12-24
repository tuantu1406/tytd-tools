package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"

	"tytd_go"
)

func main() {
	if exe, err := os.Executable(); err == nil {
		if err := os.Chdir(filepath.Dir(exe)); err != nil {
			panic(err)
		}
	}
	port := flag.String("port", "8097", "local Web UI listen port or host:port (e.g. 8080 or 127.0.0.1:8080)")
	dbPath := flag.String("db", "./phucdia-local.dat", "path to SQLite database file")
	webPass := flag.String("pass", "", "optional password to protect Web UI via HTTP Basic Auth")
	debug := flag.Bool("debug", false, "enable verbose debug logging")
	flag.Parse()

	bind := strings.TrimSpace(*port)
	if bind == "" {
		bind = "127.0.0.1:8080"
	} else if !strings.Contains(bind, ":") {
		bind = "127.0.0.1:" + bind
	}

	t := &tytd_go.TeleBot{
		Debug:        *debug,
		PersonalMode: true,
		LocalRootID:  1,
		WebPass:      strings.TrimSpace(*webPass),
	}
	t.RunLocalWeb(bind, *dbPath)
}
