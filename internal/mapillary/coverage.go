package mapillary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
)

const (
	maxTileBytes = 8 << 20
	maxJSONBytes = 4 << 20
	metersPerDeg = 111_320.0
	imageFields  = "id,sequence,geometry,compass_angle"
)

// Failures of Tile and NearestImage besides ErrInvalidToken and ErrUnreachable.
var (
	ErrNoTile    = errors.New("no mapillary tile there")
	ErrNoImagery = errors.New("no mapillary imagery near that point")
	ErrRejected  = errors.New("mapillary rejected the request")

	errNotFound = errors.New("not found")
)

// TileID addresses one slippy-map tile.
type TileID struct{ Z, X, Y int }

// Point is a WGS84 position in degrees.
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Image is a Mapillary image on a sequence.
type Image struct {
	ID       string  `json:"id"`
	Sequence string  `json:"sequence"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	// CompassAngle is the camera heading in degrees clockwise from north; nil when Mapillary has none.
	CompassAngle *float64 `json:"compass_angle,omitempty"`
}

// Tile fetches one vector tile of the public coverage layer (sequence lines and images). Tiles take the token in
// the query string; errors never carry the request URL.
func (c *Client) Tile(ctx context.Context, token string, id TileID) ([]byte, error) {
	u := fmt.Sprintf("%s/maps/vtp/mly1_public/2/%d/%d/%d?access_token=%s",
		c.TileURL, id.Z, id.X, id.Y, url.QueryEscape(token))

	body, err := c.get(ctx, u, token, maxTileBytes)
	if errors.Is(err, errNotFound) {
		return nil, ErrNoTile
	}

	return body, err
}

// NearestQuery asks for the image closest to Point within RadiusM meters, preferring the nearest one on Sequence
// when it has any image in range.
type NearestQuery struct {
	Point
	RadiusM  float64
	Sequence string
}

// NearestImage returns the image the query asks for, or ErrNoImagery when none is in range.
func (c *Client) NearestImage(ctx context.Context, token string, q NearestQuery) (Image, error) {
	images, err := c.imagesAround(ctx, token, q.Point, q.RadiusM)
	if err != nil {
		return Image{}, err
	}

	return nearest(images, q)
}

// imagesAround lists the images in a box that holds the circle of radiusM meters around p.
func (c *Client) imagesAround(ctx context.Context, token string, p Point, radiusM float64) ([]Image, error) {
	dLat := radiusM / metersPerDeg
	dLon := dLat / math.Max(math.Cos(p.Lat*math.Pi/180), 0.01)
	u := fmt.Sprintf("%s/images?fields="+imageFields+"&limit=2000&bbox=%f,%f,%f,%f",
		c.BaseURL, p.Lon-dLon, p.Lat-dLat, p.Lon+dLon, p.Lat+dLat)

	body, err := c.get(ctx, u, token, maxJSONBytes)
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("%w: images not found", ErrUnreachable)
	}

	if err != nil {
		return nil, err
	}

	var res struct {
		Data []apiImage `json:"data"`
	}

	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("%w: decode images: %w", ErrUnreachable, err)
	}

	images := make([]Image, len(res.Data))
	for i, d := range res.Data {
		images[i] = d.image()
	}

	return images, nil
}

// nearest picks the closest image in range, or the closest one on the query's sequence when it has any.
func nearest(images []Image, q NearestQuery) (Image, error) {
	if q.Sequence != "" {
		if im, ok := closest(images, q, func(im Image) bool { return im.Sequence == q.Sequence }); ok {
			return im, nil
		}
	}

	if im, ok := closest(images, q, func(Image) bool { return true }); ok {
		return im, nil
	}

	return Image{}, ErrNoImagery
}

// closest returns the image nearest the query's point, within its radius, that match accepts.
func closest(images []Image, q NearestQuery, match func(Image) bool) (Image, bool) {
	var best Image

	bestD := q.RadiusM

	found := false

	for _, im := range images {
		if d := DistanceM(q.Point, Point{Lat: im.Lat, Lon: im.Lon}); d <= bestD && match(im) {
			best, bestD, found = im, d, true
		}
	}

	return best, found
}

// get returns the body of a 200 response, or ErrUnreachable when it is over limit bytes.
func (c *Client) get(ctx context.Context, rawURL, token string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request", ErrUnreachable)
	}

	if token != "" { // image CDN links are signed and must not get the token
		req.Header.Set("Authorization", "OAuth "+token)
	}

	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}

	defer func() { _ = resp.Body.Close() }()

	if err := statusError(resp); err != nil {
		return nil, err
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %w", ErrUnreachable, err)
	}

	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%w: response over %d bytes", ErrUnreachable, limit)
	}

	return body, nil
}

// statusError maps a non-200 response to the error the caller sees, or nil for a 200.
func statusError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errNotFound
	case http.StatusBadRequest:
		return badRequest(resp.Body)
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrInvalidToken
	default:
		return fmt.Errorf("%w: status %d", ErrUnreachable, resp.StatusCode)
	}
}

// badRequest tells a 400 that blames the token (Graph API's OAuthException) from one that blames the request.
func badRequest(body io.Reader) error {
	var res struct {
		Error struct{ Type string }
	}

	_ = json.NewDecoder(io.LimitReader(body, 4<<10)).Decode(&res)

	if res.Error.Type == "OAuthException" {
		return ErrInvalidToken
	}

	return fmt.Errorf("%w: status 400", ErrRejected)
}

// DistanceM is the flat-earth distance in meters, accurate at the few-hundred-meter scale used here.
func DistanceM(a, b Point) float64 {
	dy := (b.Lat - a.Lat) * metersPerDeg
	dx := (b.Lon - a.Lon) * metersPerDeg * math.Cos(a.Lat*math.Pi/180)

	return math.Hypot(dx, dy)
}
