package treadmill

//go:generate mockgen -source=$GOFILE -destination=mock_client_test.go -package=treadmill

import (
	"context"
	"log/slog"
	"strconv"
	"time"
)

const (
	retryEvery = 3 * time.Second
	// staleAfter treats a link with no frames as dropped: not every stack reports a lost connection.
	staleAfter = 10 * time.Second
	// connectTimeout bounds one Connect call: a scan with no treadmill in range blocks until stopped,
	// which would keep Run from ever reporting Disconnected.
	connectTimeout = 15 * time.Second
	// unreachableAfter is how long failed connects keep reporting Scanning before the client reports Disconnected.
	// Long enough to ride out a few retries and a treadmill that is still waking, short enough that a UI
	// banner appears while someone is still looking at the screen.
	unreachableAfter = 30 * time.Second
)

// State is where the treadmill link stands.
//
// A client that has never connected, or lost its link, reports Scanning while it retries; an ordinary
// drop goes straight from Connected to Scanning. If unreachableAfter passes without a successful
// connection (Bluetooth off, treadmill out of range) it reports Disconnected and stays there until a
// connect succeeds, so a UI can tell an outage from a scan.
type State int

// The states a Client reports, in the order a healthy link goes through them.
const (
	Disconnected State = iota
	Scanning
	Connected
)

func (s State) String() string {
	names := [...]string{"disconnected", "scanning", "connected"}
	if s < 0 || int(s) >= len(names) {
		return "State(" + strconv.Itoa(int(s)) + ")"
	}

	return names[s]
}

// Session is one live subscription to a treadmill. There is no way to write to it.
type Session interface {
	// Done is closed when the link drops.
	Done() <-chan struct{}
	// Close ends the connection.
	Close() error
}

// Radio is the Bluetooth stack.
type Radio interface {
	// Connect finds a treadmill, connects and subscribes to its notifications, passing each to notify.
	Connect(ctx context.Context, notify func(raw []byte)) (Session, error)
}

// Client keeps a link to a treadmill and reports its frames and state.
type Client struct {
	radio  Radio
	frames chan Frame
	states chan State
	alive  chan struct{}
	state  State
}

// New returns a Client that uses radio. Call Run to start it.
func New(radio Radio) *Client {
	return &Client{
		radio:  radio,
		frames: make(chan Frame, 16),
		states: make(chan State, 8),
		alive:  make(chan struct{}, 1),
	}
}

// Frames delivers decoded frames. A frame is dropped if the consumer falls 16 behind.
func (c *Client) Frames() <-chan Frame { return c.frames }

// States delivers each change of connection state.
func (c *Client) States() <-chan State { return c.states }

// Run connects and reconnects until ctx ends.
func (c *Client) Run(ctx context.Context) {
	var lastErr string

	since := time.Now() // start, or the last time a link ended
	offline := false

	for {
		if !offline {
			c.setState(ctx, Scanning)
		}

		attempt, cancel := context.WithTimeout(ctx, connectTimeout)
		sess, err := c.radio.Connect(attempt, c.notify)

		cancel()

		switch {
		case err == nil:
			lastErr = ""
			offline = false

			c.hold(ctx, sess)

			since = time.Now()

			c.setState(ctx, Scanning)
		case ctx.Err() != nil:
			return
		default:
			lastErr = warnOnce(lastErr, err)

			if time.Since(since) >= unreachableAfter {
				offline = true

				c.setState(ctx, Disconnected)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(retryEvery):
		}
	}
}

// warnOnce logs err unless its text is last, and returns the text to pass next time. The same failure
// (no adapter, Bluetooth off) every few seconds would only flood the log.
func warnOnce(last string, err error) string {
	if msg := err.Error(); msg != last {
		slog.Warn("treadmill unavailable, retrying", "err", err)

		return msg
	}

	return last
}

// hold keeps a session until it drops, goes silent or ctx ends.
func (c *Client) hold(ctx context.Context, sess Session) {
	c.setState(ctx, Connected)

	stale := time.NewTimer(staleAfter)
	defer stale.Stop()

wait:
	for {
		select {
		case <-ctx.Done():
			break wait
		case <-sess.Done():
			break wait
		case <-stale.C:
			slog.Warn("treadmill went silent, reconnecting")

			break wait
		case <-c.alive:
			stale.Reset(staleAfter)
		}
	}

	if err := sess.Close(); err != nil {
		slog.Warn("closing treadmill link", "err", err)
	}
}

func (c *Client) notify(raw []byte) {
	f, err := Decode(raw)
	if err != nil {
		slog.Warn("ignoring treadmill frame", "err", err)

		return
	}

	select {
	case c.alive <- struct{}{}:
	default:
	}

	select {
	case c.frames <- f:
	default: // walk progress uses distance deltas, so a lost frame costs nothing
	}
}

func (c *Client) setState(ctx context.Context, s State) {
	if s == c.state {
		return
	}

	c.state = s

	select {
	case c.states <- s:
	case <-ctx.Done():
	}
}
