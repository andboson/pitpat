package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/andboson/pitpat/internal/treadmill"
	"github.com/andboson/pitpat/internal/walk"
)

// subscriberBuffer is how many events a browser may fall behind before it is dropped and must reconnect.
const subscriberBuffer = 16

// metrics is the payload of a "metrics" event. Units are metric.
type metrics struct {
	SpeedKmh  float64 `json:"speedKmh"`
	DistanceM uint32  `json:"distanceM"` // walked since the app started, from counter deltas
	ElapsedMs int64   `json:"elapsedMs"`
}

// Events fans the treadmill's frames and connection state out to every connected browser as
// Server-Sent Events: "state" events carry the state name, "metrics" events a metrics object.
// A new browser first gets the latest state and metrics.
type Events struct {
	done chan struct{}

	mu      sync.Mutex
	subs    map[chan []byte]struct{}
	state   []byte // latest "state" event, pre-encoded
	metrics []byte // latest "metrics" event, nil until the first frame
}

// NewEvents returns an Events with no browsers and the treadmill disconnected.
func NewEvents() *Events {
	return &Events{
		done:  make(chan struct{}),
		subs:  make(map[chan []byte]struct{}),
		state: encode("state", treadmill.Disconnected.String()),
	}
}

// Run publishes what arrives on frames and states until ctx ends, then closes every stream.
func (e *Events) Run(ctx context.Context, frames <-chan treadmill.Frame, states <-chan treadmill.State) {
	defer close(e.done)

	var dist walk.Distance

	for {
		select {
		case <-ctx.Done():
			return
		case s := <-states:
			slog.Info("treadmill", "state", s)
			e.publish(encode("state", s.String()), false)
		case f := <-frames:
			e.publish(encode("metrics", metrics{
				SpeedKmh:  f.SpeedKmh,
				DistanceM: dist.Add(f.DistanceM),
				ElapsedMs: f.Elapsed.Milliseconds(),
			}), true)
		}
	}
}

// ServeHTTP streams events until the browser goes away or Run ends.
func (e *Events) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	ch, snapshot := e.subscribe()
	defer e.unsubscribe(ch)

	rc := http.NewResponseController(w)

	if !send(w, rc, snapshot...) {
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-e.done:
			return
		case msg, ok := <-ch:
			if !ok || !send(w, rc, msg) { // closed: too slow, EventSource reconnects and gets a snapshot
				return
			}
		}
	}
}

// subscribe registers a browser and returns its channel with the latest events.
func (e *Events) subscribe() (chan []byte, [][]byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	ch := make(chan []byte, subscriberBuffer)
	e.subs[ch] = struct{}{}

	snapshot := [][]byte{e.state}
	if e.metrics != nil {
		snapshot = append(snapshot, e.metrics)
	}

	return ch, snapshot
}

func (e *Events) unsubscribe(ch chan []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	delete(e.subs, ch)
}

func (e *Events) subscribers() int {
	e.mu.Lock()
	defer e.mu.Unlock()

	return len(e.subs)
}

// publish remembers msg as the latest state or metrics and sends it to every browser.
func (e *Events) publish(msg []byte, isMetrics bool) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if isMetrics {
		e.metrics = msg
	} else {
		e.state = msg
	}

	for ch := range e.subs {
		select {
		case ch <- msg:
		default:
			delete(e.subs, ch)
			close(ch)
		}
	}
}

// send writes events and flushes them, reporting whether the browser is still there.
func send(w http.ResponseWriter, rc *http.ResponseController, msgs ...[]byte) bool {
	for _, m := range msgs {
		if _, err := w.Write(m); err != nil {
			return false
		}
	}

	return rc.Flush() == nil
}

func encode(name string, v any) []byte {
	data, err := json.Marshal(v)
	if err != nil { // a string or a struct of numbers always marshals
		panic(fmt.Sprintf("encode %s event: %v", name, err))
	}

	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", name, data)
}
