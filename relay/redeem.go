package relay

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

var errUnknownCode = errors.New("no pending invite with this code")

// redeem serves POST /v1/redeem: a pending invite code for a new relay pass.
// Failures (400, 403) count towards the rate limits; successes don't.
func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip, now := clientIP(r), time.Now()
	if !s.failures.allowed(ip, now) {
		s.answer(w, http.StatusTooManyRequests, "error", "rate_limited", "")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, s.cfg.RedeemMaxBodyBytes)).Decode(&req)
	code, ok := NormalizeCode(req.Code)
	if err != nil || !ok {
		s.failures.fail(ip, now)
		s.answer(w, http.StatusBadRequest, "error", "bad_request", "")
		return
	}

	pass := NewPass()
	var name string
	err = s.store.update(func(st State) (State, error) {
		next, n, ok := st.Redeem(hashString(code), hashString(pass), now.UTC().Truncate(time.Second))
		if !ok {
			return st, errUnknownCode
		}
		name = n
		return next, nil
	})
	switch {
	case errors.Is(err, errUnknownCode):
		s.failures.fail(ip, now)
		s.answer(w, http.StatusForbidden, "error", "invalid_code", "")
	case err != nil:
		s.log.Error("saving the state", "error", err.Error())
		s.answer(w, http.StatusInternalServerError, "error", "internal", "")
	default:
		s.answer(w, http.StatusOK, "pass", pass, name)
	}
}

// answer writes {key: value} and logs the redemption: its result and the
// invite's name, never the code or the pass.
func (s *Server) answer(w http.ResponseWriter, status int, key, value, name string) {
	result := value
	if key == "pass" {
		result = "ok"
	}
	s.log.Info("redeem", "name", name, "result", result)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{key: value})
}
