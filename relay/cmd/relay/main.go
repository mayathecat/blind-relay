// Command relay runs the relay server.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"relay/internal/relay"
)

func main() {
	configPath := flag.String("config", "/etc/relay/config.json", "path to the config file")
	flag.Parse()
	if err := run(*configPath); err != nil {
		log.Fatal(err)
	}
}

func run(configPath string) error {
	cfg, err := relay.LoadConfig(configPath)
	if err != nil {
		return err
	}
	passes, err := relay.LoadPasses(cfg.PassesFile)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           relay.NewServer(cfg, passes).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("relay listening on %s", cfg.Listen)
	return srv.ListenAndServe()
}
