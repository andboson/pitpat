// Package nominatim searches places with OpenStreetMap's Nominatim, within its usage policy: an identifying
// User-Agent and at most one request per second.
package nominatim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	defaultBaseURL = "https://nominatim.openstreetmap.org"
	minInterval    = time.Second
	// maxWait is how long a search may queue behind others before it is refused.
	maxWait    = 3 * time.Second
	maxResults = 5
	maxBody    = 1 << 20
)

// Failures of Search and Reverse.
var (
	ErrBusy        = errors.New("too many searches, try again in a moment")
	ErrUnreachable = errors.New("couldn't reach nominatim")
)

// Place is one search result. BBox is south, north, west, east, or empty when Nominatim gave none.
type Place struct {
	Name string    `json:"name"`
	Lat  float64   `json:"lat"`
	Lon  float64   `json:"lon"`
	BBox []float64 `json:"bbox,omitempty"`
}

// Client searches Nominatim; HTTP and BaseURL are injectable for tests. Use one Client for all requests so the
// rate limit holds across them.
type Client struct {
	HTTP      *http.Client
	BaseURL   string
	UserAgent string

	mu   sync.Mutex
	next time.Time
}

// NewClient returns a client for the public Nominatim that identifies itself as userAgent.
func NewClient(userAgent string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}, BaseURL: defaultBaseURL, UserAgent: userAgent}
}

// Search returns places matching q, best first, or none. It waits its turn under the one-request-per-second limit
// and returns ErrBusy instead when the wait would pass maxWait.
func (c *Client) Search(ctx context.Context, q string) ([]Place, error) {
	var raw []struct {
		Name string   `json:"display_name"`
		Lat  string   `json:"lat"`
		Lon  string   `json:"lon"`
		BBox []string `json:"boundingbox"`
	}

	if err := c.get(ctx, fmt.Sprintf("/search?format=jsonv2&limit=%d&q=%s", maxResults, url.QueryEscape(q)), &raw); err != nil {
		return nil, err
	}

	places := make([]Place, 0, len(raw))

	for _, r := range raw {
		if p, ok := toPlace(r.Name, r.Lat, r.Lon, r.BBox); ok {
			places = append(places, p)
		}
	}

	return places, nil
}

// Reverse returns the name of the place at lat, lon, or "" when Nominatim knows none there. It shares Search's
// spacing, so it returns ErrBusy the same way.
func (c *Client) Reverse(ctx context.Context, lat, lon float64) (string, error) {
	var raw struct {
		Name string `json:"display_name"`
	}

	q := fmt.Sprintf("/reverse?format=jsonv2&zoom=16&lat=%s&lon=%s",
		strconv.FormatFloat(lat, 'f', -1, 64), strconv.FormatFloat(lon, 'f', -1, 64))
	if err := c.get(ctx, q, &raw); err != nil {
		return "", err
	}

	return raw.Name, nil
}

// get waits its turn, then decodes the JSON answer to pathQuery into out.
func (c *Client) get(ctx context.Context, pathQuery string, out any) error {
	if err := c.wait(ctx); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+pathQuery, nil)
	if err != nil {
		return fmt.Errorf("%w: build request: %w", ErrUnreachable, err)
	}

	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", ErrUnreachable, resp.StatusCode)
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("%w: decode: %w", ErrUnreachable, err)
	}

	return nil
}

// wait reserves the next free slot, at least minInterval after the previous one, and sleeps until it.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()

	now := time.Now()

	slot := now
	if c.next.After(now) {
		slot = c.next
	}

	if slot.Sub(now) > maxWait {
		c.mu.Unlock()

		return ErrBusy
	}

	c.next = slot.Add(minInterval)

	c.mu.Unlock()

	t := time.NewTimer(slot.Sub(now))
	defer t.Stop()

	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for nominatim slot: %w", ctx.Err())
	}
}

func toPlace(name, lat, lon string, bbox []string) (Place, bool) {
	p := Place{Name: name}

	var latErr, lonErr error

	p.Lat, latErr = strconv.ParseFloat(lat, 64)
	p.Lon, lonErr = strconv.ParseFloat(lon, 64)

	if latErr != nil || lonErr != nil {
		return Place{}, false
	}

	for _, s := range bbox {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			p.BBox = nil

			break
		}

		p.BBox = append(p.BBox, f)
	}

	if len(p.BBox) != 4 {
		p.BBox = nil
	}

	return p, true
}
