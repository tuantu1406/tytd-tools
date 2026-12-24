package main

import (
	"flag"
	"strings"

	"tytd_go"
)

func main() {
	port := flag.String("port", "8081", "Web UI listen port or host:port (default 127.0.0.1:8081)")
	dataPath := flag.String("data", "./leveler_state.json", "path to leveler accounts/config state file")
	webPass := flag.String("pass", "", "optional password to protect Web UI via HTTP Basic Auth")
	flag.Parse()

	bind := strings.TrimSpace(*port)
	if bind == "" {
		bind = "127.0.0.1:8081"
	} else if !strings.Contains(bind, ":") {
		bind = "127.0.0.1:" + bind
	}

	tytd_go.RunLevelerWeb(bind, *dataPath, strings.TrimSpace(*webPass))
}
