// Command relay runs the relay server. It logs JSON lines to stdout.
package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"relay"
)

func main() {
	configPath := flag.String("config", "/etc/relay/config.json", "path to the config file")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(*configPath, log); err != nil {
		log.Error("relay stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(configPath string, log *slog.Logger) error {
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
		Handler:           relay.NewServer(cfg, passes, log).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Info("relay listening", "address", cfg.Listen)
	return srv.ListenAndServe()
}
