package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/treadmill"
	"github.com/andboson/pitpat/internal/walk"
)

// subscriberBuffer is how many events a browser may fall behind before it is dropped and must reconnect.
const subscriberBuffer = 16

// writeTimeout is how long one write to a browser may block before the browser is given up on.
const writeTimeout = 10 * time.Second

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
	total   uint32 // distanceM of that event
	walk    []byte // latest "walk" event, nil until a walk starts
	ui      []byte // latest "ui" event: what the main page shows, nil until it says

	onSpeed func(kmh float64, elapsed time.Duration) // called for every frame
}

// NewEvents returns an Events with no browsers and the treadmill disconnected.
func NewEvents() *Events {
	return &Events{
		done:  make(chan struct{}),
		subs:  make(map[chan []byte]struct{}),
		state: encode("state", treadmill.Disconnected.String()),
	}
}

// OnSpeed has f called with the speed and elapsed time of every frame; safe to call while Run is running.
func (e *Events) OnSpeed(f func(kmh float64, elapsed time.Duration)) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.onSpeed = f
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
			e.setState(encode("state", s.String()))
		case f := <-frames:
			total := dist.Add(f.DistanceM)
			e.setDistance(total)
			e.setMetrics(encode("metrics", metrics{
				SpeedKmh:  f.SpeedKmh,
				DistanceM: total,
				ElapsedMs: f.Elapsed.Milliseconds(),
			}))

			e.mu.Lock()
			onSpeed := e.onSpeed
			e.mu.Unlock()

			if onSpeed != nil {
				onSpeed(f.SpeedKmh, f.Elapsed)
			}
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

// Distance is the metres walked since the app started, as the latest "metrics" event says.
func (e *Events) Distance() uint32 {
	e.mu.Lock()
	defer e.mu.Unlock()

	return e.total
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

	if e.walk != nil {
		snapshot = append(snapshot, e.walk)
	}

	if e.ui != nil {
		snapshot = append(snapshot, e.ui)
	}

	return ch, snapshot
}

func (e *Events) unsubscribe(ch chan []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	delete(e.subs, ch)
}

func (e *Events) setDistance(total uint32) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.total = total
}

// setState remembers msg as the latest "state" event and sends it to every browser.
func (e *Events) setState(msg []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.state = msg
	e.broadcast(msg)
}

// setWalk remembers the walk's phase as the latest "walk" event and sends it to every browser.
func (e *Events) setWalk(p walk.Phase) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.walk = encode("walk", p.String())
	e.broadcast(e.walk)
}

// setUI remembers msg as the latest "ui" event and sends it to every browser.
func (e *Events) setUI(msg []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.ui = msg
	e.broadcast(msg)
}

// notify sends one event to every browser without remembering it: it is news, not state.
func (e *Events) notify(name string, v any) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.broadcast(encode(name, v))
}

// setMetrics remembers msg as the latest "metrics" event and sends it to every browser.
func (e *Events) setMetrics(msg []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.metrics = msg
	e.broadcast(msg)
}

// broadcast sends msg to every browser, dropping any that is full. The caller holds e.mu.
func (e *Events) broadcast(msg []byte) {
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
		// a browser that stops reading would block the write and hold up Shutdown
		_ = rc.SetWriteDeadline(time.Now().Add(writeTimeout))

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
