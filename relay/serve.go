package relay

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// serve runs the relay until its HTTP server stops.
func serve(cfg Config, log *slog.Logger) error {
	s, err := NewServer(cfg, log)
	if err != nil {
		return err
	}
	ln, err := listenAdmin(cfg.AdminSocket)
	if err != nil {
		return err
	}
	defer ln.Close()
	go s.serveAdmin(ln)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.maintain(ctx)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Info("relay listening", "address", cfg.Listen)
	return srv.ListenAndServe()
}

// maintain saves pass uses and usage, and prunes the state, at the configured intervals.
func (s *Server) maintain(ctx context.Context) {
	save := time.NewTicker(time.Duration(s.cfg.StateSaveInterval))
	defer save.Stop()
	prune := time.NewTicker(time.Duration(s.cfg.PruneInterval))
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-save.C:
			s.save()
		case <-prune.C:
			s.prune()
		}
	}
}

// save adds the bytes of connected hosts to their passes' usage and saves the
// pass uses and usage.
func (s *Server) save() {
	for _, host := range s.hub.hosts() {
		s.reportUsage(host)
	}
	if err := s.store.flush(); err != nil {
		s.log.Error("saving the state", "error", err.Error())
	}
}

func (s *Server) prune() {
	now := time.Now().UTC()
	err := s.store.update(func(st State) (State, error) {
		return st.Prune(now, time.Duration(s.cfg.PruneAfter)), nil
	})
	if err != nil {
		s.log.Error("saving the state", "error", err.Error())
	}
}
