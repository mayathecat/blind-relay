// Command loadtest opens many channels on a relay and sends timestamped
// frames both ways. It reports lost frames, latency and close codes.
//
//	RELAY_PASS=... go run ./cmd/loadtest -url wss://<host>/v1/connect
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type options struct {
	url      string
	pass     string
	channels int
	rate     float64 // frames per second, per peer
	size     int     // bytes per frame
	duration time.Duration
	ramp     float64 // channels opened per second
}

const drain = 2 * time.Second // after sending stops, time for frames still on the way

func main() {
	o := options{pass: os.Getenv("RELAY_PASS")}
	flag.StringVar(&o.url, "url", "ws://127.0.0.1:8080/v1/connect", "relay URL")
	flag.IntVar(&o.channels, "channels", 500, "channels (one host and one client each)")
	flag.Float64Var(&o.rate, "rate", 1, "frames per second, per peer")
	flag.IntVar(&o.size, "size", 64, "bytes per frame (at least 8)")
	flag.DurationVar(&o.duration, "duration", 5*time.Minute, "how long all channels send together")
	flag.Float64Var(&o.ramp, "ramp", 20, "channels opened per second")
	flag.Parse()
	if o.pass == "" || o.size < 8 || o.channels < 1 || o.rate <= 0 || o.ramp <= 0 {
		fmt.Fprintln(os.Stderr, "set RELAY_PASS; -size must be at least 8; -channels, -rate and -ramp positive")
		os.Exit(2)
	}
	fmt.Printf("%d channels, %g frames/s per peer, %d B, %s after a %s ramp\n",
		o.channels, o.rate, o.size, o.duration, rampTime(o))
	fmt.Print(run(o).String())
}

func rampTime(o options) time.Duration {
	return time.Duration(float64(o.channels) / o.ramp * float64(time.Second))
}

// result of a run, or of one channel; merged with add.
type result struct {
	connected int
	refused   map[int]int // close code when joining -> channels
	closed    map[int]int // close code of a peer closed during the run -> peers
	sent      int
	received  int
	latencies []time.Duration
}

func (r result) add(o result) result {
	return result{
		connected: r.connected + o.connected,
		refused:   addCounts(r.refused, o.refused),
		closed:    addCounts(r.closed, o.closed),
		sent:      r.sent + o.sent,
		received:  r.received + o.received,
		latencies: append(slices.Clone(r.latencies), o.latencies...),
	}
}

func addCounts(a, b map[int]int) map[int]int {
	sum := map[int]int{}
	for _, m := range []map[int]int{a, b} {
		for k, v := range m {
			sum[k] += v
		}
	}
	return sum
}

func (r result) String() string {
	s := fmt.Sprintf("channels connected: %d, refused: %v\n", r.connected, r.refused)
	s += fmt.Sprintf("peers closed during the run: %v\n", r.closed)
	s += fmt.Sprintf("frames sent: %d, received: %d, lost: %d\n", r.sent, r.received, r.sent-r.received)
	if len(r.latencies) > 0 {
		l := slices.Sorted(slices.Values(r.latencies))
		at := func(p float64) time.Duration { return l[int(p*float64(len(l)-1))].Round(time.Millisecond) }
		s += fmt.Sprintf("latency p50: %s, p90: %s, p99: %s, max: %s\n", at(0.5), at(0.9), at(0.99), at(1))
	}
	return s
}

// run opens the channels at the ramp rate; all of them stop sending together.
func run(o options) result {
	ctx, cancel := context.WithTimeout(context.Background(), rampTime(o)+o.duration)
	defer cancel()
	results := make(chan result)
	interval := time.Duration(float64(time.Second) / o.ramp)
	for i := range o.channels {
		go func() {
			time.Sleep(time.Duration(i) * interval)
			results <- runChannel(ctx, o)
		}()
	}
	total := result{}
	for range o.channels {
		total = total.add(<-results)
	}
	return total
}

func runChannel(ctx context.Context, o options) result {
	channel := newChannelID()
	host, code := join(o, fmt.Sprintf(`{"v":1,"role":"host","channel":"%s","pass":"%s"}`, channel, o.pass))
	if code != 0 {
		return result{refused: map[int]int{code: 1}}
	}
	defer host.CloseNow()
	client, code := join(o, fmt.Sprintf(`{"v":1,"role":"client","channel":"%s"}`, channel))
	if code != 0 {
		host.Close(websocket.StatusNormalClosure, "")
		return result{refused: map[int]int{code: 1}}
	}
	defer client.CloseNow()

	hostRead, clientRead := startReading(ctx, host), startReading(ctx, client)
	var wg sync.WaitGroup
	var hostSent, clientSent int
	wg.Go(func() { hostSent = send(ctx, host, o) })
	wg.Go(func() { clientSent = send(ctx, client, o) })
	wg.Wait()
	time.Sleep(drain)
	client.Close(websocket.StatusNormalClosure, "") // client first: a host leaving closes its client
	host.Close(websocket.StatusNormalClosure, "")

	return result{connected: 1, sent: hostSent + clientSent}.add(<-hostRead).add(<-clientRead)
}

func newChannelID() string {
	id := make([]byte, 32)
	rand.Read(id)
	return base64.RawURLEncoding.EncodeToString(id)
}

// join connects and sends hello. It returns the connection, or the close code that refused it.
func join(o options, hello string) (*websocket.Conn, int) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, o.url, nil)
	if err != nil {
		return nil, -1
	}
	conn.SetReadLimit(-1)
	if err := conn.Write(ctx, websocket.MessageText, []byte(hello)); err != nil {
		conn.CloseNow()
		return nil, int(websocket.CloseStatus(err))
	}
	if _, _, err := conn.Read(ctx); err != nil { // "ready"
		conn.CloseNow()
		return nil, int(websocket.CloseStatus(err))
	}
	return conn, 0
}

// send writes a timestamped frame at the rate until ctx ends, and returns how many it sent.
func send(ctx context.Context, conn *websocket.Conn, o options) int {
	ticker := time.NewTicker(time.Duration(float64(time.Second) / o.rate))
	defer ticker.Stop()
	frame := make([]byte, o.size)
	sent := 0
	for {
		select {
		case <-ctx.Done():
			return sent
		case <-ticker.C:
			binary.BigEndian.PutUint64(frame, uint64(time.Now().UnixNano()))
			// Not ctx: an expired context would close the connection.
			wctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := conn.Write(wctx, websocket.MessageBinary, frame)
			cancel()
			if err != nil {
				return sent
			}
			sent++
		}
	}
}

// startReading reads until the connection closes; the result arrives on the channel.
func startReading(runCtx context.Context, conn *websocket.Conn) <-chan result {
	done := make(chan result, 1)
	go func() {
		r := result{}
		for {
			typ, data, err := conn.Read(context.Background())
			if err != nil {
				if runCtx.Err() == nil && !errors.Is(err, context.Canceled) { // closed before the end
					r.closed = map[int]int{int(websocket.CloseStatus(err)): 1}
				}
				done <- r
				return
			}
			if typ == websocket.MessageBinary && len(data) >= 8 {
				sentAt := time.Unix(0, int64(binary.BigEndian.Uint64(data)))
				r.received++
				r.latencies = append(r.latencies, time.Since(sentAt))
			}
		}
	}()
	return done
}
