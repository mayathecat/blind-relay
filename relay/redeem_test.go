package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// invite adds an invite for name to the relay's state and returns its code.
func invite(t *testing.T, s *Server, name string, expires time.Duration) string {
	t.Helper()
	resp := s.invite(name, expires, time.Now().UTC().Truncate(time.Second))
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	return resp.Code
}

// post redeems body from ip and returns the status and the decoded body.
func post(t *testing.T, ts *httptest.Server, ip, body string) (int, map[string]string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/redeem", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ip)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	data, _ := io.ReadAll(resp.Body)
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("body %q: %v", data, err)
	}
	return resp.StatusCode, m
}

func codeBody(code string) string {
	return `{"code":"` + code + `"}`
}

func TestRedeemGivesAWorkingPass(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig())
	code := invite(t, s, "alice", time.Hour)

	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	status, body := post(t, ts, "198.51.100.1", codeBody(typed))
	if status != http.StatusOK || body["pass"] == "" {
		t.Fatalf("%d %v", status, body)
	}
	hello := `{"v":1,"role":"host","channel":"` + testChannel + `","pass":"` + body["pass"] + `"}`
	join(t, ts, hello, false)

	if status, body := post(t, ts, "198.51.100.1", codeBody(code)); status != http.StatusForbidden || body["error"] != "invalid_code" {
		t.Fatalf("second redemption: %d %v", status, body)
	}
}

func TestRedeemRefusesWithOneError(t *testing.T) {
	cfg := testConfig()
	cfg.RedeemFailuresPerIPPerHour = 100
	s, ts, _ := startRelay(t, cfg)
	expired := NewInviteCode()
	normalized, _ := NormalizeCode(expired)
	s.store.update(func(st State) (State, error) {
		now := time.Now().UTC()
		return st.WithInvite("expired", hashString(normalized), now.Add(-2*time.Hour), now.Add(-time.Hour)), nil
	})
	revoked := invite(t, s, "revoked", time.Hour)
	s.revoke("revoked", time.Now().UTC())

	for name, code := range map[string]string{
		"expired": expired,
		"revoked": revoked,
		"unknown": "0000-0000-0000-0000",
	} {
		status, body := post(t, ts, "198.51.100.1", codeBody(code))
		if status != http.StatusForbidden || len(body) != 1 || body["error"] != "invalid_code" {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
}

func TestRedeemBadRequests(t *testing.T) {
	cfg := testConfig()
	cfg.RedeemFailuresPerIPPerHour = 100
	s, ts, _ := startRelay(t, cfg)
	code := invite(t, s, "alice", time.Hour)
	for name, body := range map[string]string{
		"not JSON":   `{"code":`,
		"no code":    `{}`,
		"not string": `{"code":5}`,
		"too short":  `{"code":"K7QM-2XWP"}`,
		"bad char":   `{"code":"K7QM-2XWP-9HJD-4RTU"}`,
		"over 1 KiB": `{"code":"` + code + `","x":"` + strings.Repeat("x", 1024) + `"}`,
	} {
		status, got := post(t, ts, "198.51.100.1", body)
		if status != http.StatusBadRequest || got["error"] != "bad_request" {
			t.Errorf("%s: %d %v", name, status, got)
		}
	}
	if status, _ := post(t, ts, "198.51.100.1", codeBody(code)); status != http.StatusOK {
		t.Fatalf("the code was used up by a refused request: %d", status)
	}
}

func TestRedeemConcurrently(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig())
	code := invite(t, s, "alice", time.Hour)
	var wg sync.WaitGroup
	statuses := make(chan int, 10)
	for range 10 {
		wg.Go(func() {
			status, _ := post(t, ts, "198.51.100.1", codeBody(code))
			statuses <- status
		})
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[http.StatusOK] != 1 || counts[http.StatusForbidden] != 9 {
		t.Fatalf("statuses %v, want one 200 and nine 403", counts)
	}
	if passes := s.store.current().Passes; len(passes) != 2 { // the test pass and alice's
		t.Fatalf("%d passes", len(passes))
	}
}

func TestRedeemFailuresPerIP(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig()) // 10 failures per IP and hour
	code := invite(t, s, "alice", time.Hour)
	for i := range 10 {
		if status, _ := post(t, ts, "198.51.100.1", codeBody("0000-0000-0000-0000")); status != http.StatusForbidden {
			t.Fatalf("attempt %d: %d", i+1, status)
		}
	}
	if status, body := post(t, ts, "198.51.100.1", codeBody(code)); status != http.StatusTooManyRequests || body["error"] != "rate_limited" {
		t.Fatalf("11th attempt: %d %v", status, body)
	}
	if status, _ := post(t, ts, "198.51.100.2", codeBody(code)); status != http.StatusOK {
		t.Fatalf("another IP: %d", status)
	}
}

func TestRedeemSuccessesDontCount(t *testing.T) {
	cfg := testConfig()
	cfg.RedeemFailuresPerIPPerHour = 1
	s, ts, _ := startRelay(t, cfg)
	for range 3 {
		if status, _ := post(t, ts, "198.51.100.1", codeBody(invite(t, s, "alice", time.Hour))); status != http.StatusOK {
			t.Fatalf("redemption: %d", status)
		}
	}
	if status, _ := post(t, ts, "198.51.100.1", `{}`); status != http.StatusBadRequest {
		t.Fatalf("first failure: %d", status)
	}
	if status, _ := post(t, ts, "198.51.100.1", `{}`); status != http.StatusTooManyRequests {
		t.Fatalf("second failure: %d", status)
	}
}

func TestRedeemFailuresFromAllIPs(t *testing.T) {
	cfg := testConfig()
	cfg.RedeemFailuresPerHour = 3
	_, ts, _ := startRelay(t, cfg)
	for _, ip := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3"} {
		post(t, ts, ip, codeBody("0000-0000-0000-0000"))
	}
	if status, _ := post(t, ts, "198.51.100.4", codeBody("0000-0000-0000-0000")); status != http.StatusTooManyRequests {
		t.Fatalf("4th failure from all IPs: %d", status)
	}
}

func TestRedeemFailedSaveKeepsTheCode(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig())
	code := invite(t, s, "alice", time.Hour)
	dir := filepath.Dir(s.cfg.StateFile)
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if status, body := post(t, ts, "198.51.100.1", codeBody(code)); status != http.StatusInternalServerError || body["error"] != "internal" {
		t.Fatalf("%d %v", status, body)
	}
	os.Chmod(dir, 0o700)
	if status, _ := post(t, ts, "198.51.100.1", codeBody(code)); status != http.StatusOK {
		t.Fatalf("after the disk recovered: %d", status)
	}
}

func TestRevokeClosesHosts(t *testing.T) {
	s, ts, _ := startRelay(t, testConfig())
	_, body := post(t, ts, "198.51.100.1", codeBody(invite(t, s, "alice", time.Hour)))
	hello := `{"v":1,"role":"host","channel":"` + testChannel + `","pass":"` + body["pass"] + `"}`
	host := join(t, ts, hello, false)
	client := join(t, ts, clientHello(testChannel), true)
	other := join(t, ts, hostHello(strings.Repeat("B", 43)), false) // the test pass

	if resp := s.revoke("alice", time.Now().UTC()); resp.Error != "" || resp.Passes != 1 {
		t.Fatalf("revoke: %+v", resp)
	}
	expectClose(t, host, CodeInvalidPass)
	expectClose(t, client, CodeHostOffline)

	again := dial(t, ts)
	sendText(t, again, hello)
	expectClose(t, again, CodeInvalidPass)

	waitFor(t, "only the other host's channel", func() bool { return s.hub.size() == 1 })
	other.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "an empty channel table", func() bool { return s.hub.size() == 0 })
}

func TestRedeemLogs(t *testing.T) {
	s, ts, logs := startRelay(t, testConfig())
	code := invite(t, s, "alice", time.Hour)
	normalized, _ := NormalizeCode(code)
	_, body := post(t, ts, "198.51.100.1", codeBody(code))
	post(t, ts, "198.51.100.1", codeBody(code))
	post(t, ts, "198.51.100.1", `{}`)

	all := strings.Join(logs.lines(), "\n")
	for _, secret := range []string{code, normalized, hashString(normalized), body["pass"], hashString(body["pass"]), "198.51.100.1", "127.0.0.1"} {
		if strings.Contains(all, secret) {
			t.Errorf("logs contain %q:\n%s", secret, all)
		}
	}
	for _, want := range []string{
		`"msg":"redeem","name":"alice","result":"ok"`,
		`"msg":"redeem","name":"","result":"invalid_code"`,
		`"msg":"redeem","name":"","result":"bad_request"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no log line with %s:\n%s", want, all)
		}
	}
}
