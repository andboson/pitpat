package walk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/gpx"
	"github.com/andboson/pitpat/internal/mapillary"
)

// idLayout names a walk by its start, to the second, in local time; it has no characters a file name refuses.
const idLayout = "20060102-150405"

// headingBaseM is how far back a saved walk's final direction is measured from.
const headingBaseM = 10.0

// ErrNoWalk is why GPX or End found no such saved walk.
var ErrNoWalk = errors.New("no such walk")

var errEmptyTrack = errors.New("no points in the track")

// Summary is one saved walk, as walks/index.json holds it.
type Summary struct {
	ID        string    `json:"id"`   // the GPX file's name without .gpx
	Kind      Kind      `json:"kind"` // empty in an entry saved before there were two
	Start     time.Time `json:"start"`
	Place     string    `json:"place"` // of the start; empty when the lookup failed
	Lat       float64   `json:"lat"`   // of the start, for a page to show when Place is empty
	Lon       float64   `json:"lon"`
	DistanceM float64   `json:"distanceM"`
	MovingS   float64   `json:"movingS"`
	AvgKmh    float64   `json:"avgKmh"`
}

// NewSummary sums up r, which must have moved (DistanceM > 0) and have a track. Average speed is distance over
// moving time, 0 when no time was counted.
func NewSummary(r Record, place string) Summary {
	s := Summary{
		ID: r.Start.Format(idLayout), Kind: r.Kind, Start: r.Start, Place: place, Lat: r.Points[0].Lat, Lon: r.Points[0].Lon,
		DistanceM: r.DistanceM, MovingS: r.Moved.Seconds(),
	}

	if s.MovingS > 0 {
		s.AvgKmh = s.DistanceM / s.MovingS * 3.6
	}

	return s
}

// History is the saved walks in a directory: <id>.gpx files and index.json.
type History struct {
	dir string
	mu  sync.Mutex // serializes read-modify-write of the index
}

// NewHistory returns the history kept in dir, which is created on the first save.
func NewHistory(dir string) *History { return &History{dir: dir} }

// List returns the saved walks, newest first. A missing index is an empty history.
func (h *History) List() ([]Summary, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	all, err := h.load()
	if err != nil {
		return nil, err
	}

	slices.Reverse(all)

	return all, nil
}

// Add writes the walk's GPX file (under a unique id, suffixed when s.ID is taken) and then appends its summary to the index, both atomically.
func (h *History) Add(s Summary, pts []gpx.Point) error {
	var buf bytes.Buffer
	if err := gpx.Write(&buf, "pitpat walk "+s.Start.Format("2006-01-02 15:04"), pts); err != nil {
		return fmt.Errorf("encode walk: %w", err)
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	all, err := h.load() // before writing anything: a broken index must not be replaced
	if err != nil {
		return err
	}

	base := s.ID // same-second starts get -2, -3, ...
	for n := 2; slices.ContainsFunc(all, func(o Summary) bool { return o.ID == s.ID }); n++ {
		s.ID = fmt.Sprintf("%s-%d", base, n)
	}

	if err := h.write(s.ID+".gpx", buf.Bytes()); err != nil {
		return err
	}

	data, err := json.MarshalIndent(append(all, s), "", "  ")
	if err != nil {
		return fmt.Errorf("encode walk index: %w", err)
	}

	return h.write("index.json", data)
}

// GPX returns the file of the saved walk id; an id the index doesn't hold (a path included) is ErrNoWalk.
func (h *History) GPX(id string) ([]byte, error) {
	_, data, err := h.find(id)

	return data, err
}

// End is where a saved walk stopped.
type End struct {
	Kind    Kind
	At      mapillary.Point
	Heading *float64 // degrees clockwise from north; nil when the track never left one spot
}

// End reads where the saved walk id stopped; an unknown id is ErrNoWalk.
func (h *History) End(id string) (End, error) {
	saved, data, err := h.find(id)
	if err != nil {
		return End{}, err
	}

	pts, err := gpx.Read(bytes.NewReader(data))
	if err != nil {
		return End{}, fmt.Errorf("walk %s: %w", id, err)
	}

	if len(pts) == 0 {
		return End{}, fmt.Errorf("walk %s: %w", id, errEmptyTrack)
	}

	end := End{Kind: Photo, At: mapillary.Point{Lat: pts[len(pts)-1].Lat, Lon: pts[len(pts)-1].Lon}}
	if saved.Kind == Generated {
		end.Kind = Generated
	}

	end.Heading = headingInto(pts, end.At)

	return end, nil
}

// headingInto is the direction of travel into at, the end of pts, measured from the latest point headingBaseM away,
// else from the farthest one: the last metre alone can be a stray GPS fix between two photos.
func headingInto(pts []gpx.Point, at mapillary.Point) *float64 {
	from, farM := at, 0.0

	for _, p := range slices.Backward(pts) {
		q := mapillary.Point{Lat: p.Lat, Lon: p.Lon}
		if m := mapillary.DistanceM(at, q); m > farM {
			from, farM = q, m
		}

		if farM >= headingBaseM {
			break
		}
	}

	if farM == 0 {
		return nil
	}

	return new(mapillary.Bearing(from, at))
}

// find reads the index once for the entry of the saved walk id, and its GPX file.
func (h *History) find(id string) (Summary, []byte, error) {
	all, err := h.List()
	if err != nil {
		return Summary{}, nil, err
	}

	i := slices.IndexFunc(all, func(s Summary) bool { return s.ID == id })
	if i < 0 {
		return Summary{}, nil, ErrNoWalk
	}

	data, err := os.ReadFile(filepath.Join(h.dir, id+".gpx")) //nolint:gosec // G304: id is one the index holds, which Add built from a time.
	if err != nil {
		return Summary{}, nil, fmt.Errorf("read walk: %w", err)
	}

	return all[i], data, nil
}

func (h *History) load() ([]Summary, error) {
	data, err := os.ReadFile(filepath.Join(h.dir, "index.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read walk index: %w", err)
	}

	var all []Summary
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("parse walk index: %w", err)
	}

	return all, nil
}

// write replaces dir/name through a temp file and a rename, so a crash never leaves it half-written.
func (h *History) write(name string, data []byte) error {
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		return fmt.Errorf("create walks dir: %w", err)
	}

	path := filepath.Join(h.dir, name)
	tmp := path + ".tmp"

	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("write %s: %w", name, err)
	}

	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("replace %s: %w", name, err)
	}

	return nil
}
