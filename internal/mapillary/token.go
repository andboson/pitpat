// Package mapillary talks to the Mapillary API.
package mapillary

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// defaultBaseURL is Mapillary's Graph API.
const defaultBaseURL = "https://graph.mapillary.com"

// ValidateToken's two failure kinds, so callers can tell a bad token from an outage.
var (
	ErrInvalidToken = errors.New("mapillary rejected the token")
	ErrUnreachable  = errors.New("couldn't reach mapillary")
)

// defaultTileURL is Mapillary's vector-tile host.
const defaultTileURL = "https://tiles.mapillary.com"

// Client is a Mapillary API client; HTTP, BaseURL and TileURL are injectable for tests. A nil HTTP means NewClient's
// default.
type Client struct {
	HTTP    *http.Client
	BaseURL string
	TileURL string
}

// NewClient returns a client for the real Mapillary API.
func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}, BaseURL: defaultBaseURL, TileURL: defaultTileURL}
}

// ValidateToken makes one minimal authenticated request: a one-image search in a tiny box.
// It returns ErrInvalidToken when Mapillary rejects the token, ErrUnreachable for anything else that fails.
func (c *Client) ValidateToken(ctx context.Context, token string) error {
	// A control character can't go in a header, so no token containing one can be valid.
	if strings.ContainsFunc(token, unicode.IsControl) {
		return ErrInvalidToken
	}

	const probe = "/images?fields=id&limit=1&bbox=-0.0005,51.5,0.0005,51.5005"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+probe, nil)
	if err != nil {
		return fmt.Errorf("%w: build request: %w", ErrUnreachable, err)
	}

	// The header, not an access_token query parameter, keeps the token out of URLs and error messages.
	req.Header.Set("Authorization", "OAuth "+token)

	resp, err := c.do(req)
	if err != nil {
		return err
	}

	defer func() { _ = resp.Body.Close() }()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusBadRequest, resp.StatusCode == http.StatusUnauthorized,
		resp.StatusCode == http.StatusForbidden:
		return ErrInvalidToken
	default:
		return fmt.Errorf("%w: status %d", ErrUnreachable, resp.StatusCode)
	}
}

// do sends req and wraps a transport failure as ErrUnreachable without the request URL, which may carry the token.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	hc := c.HTTP
	if hc == nil {
		hc = NewClient().HTTP
	}

	resp, err := hc.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}

		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}

	return resp, nil
}
