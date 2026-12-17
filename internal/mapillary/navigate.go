package mapillary

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
)

const (
	junctionRadiusM = 15.0 // another sequence this close to the current image makes a junction
	stayOnBiasDeg   = 10.0 // the current sequence wins against a branch that is not clearly straighter
	idBatch         = 100
)

// ErrEndOfPath means no unvisited image is reachable, even by turning around at an earlier junction.
// ErrNoBranch means the requested branch is not an option at this step.
var (
	ErrEndOfPath = errors.New("end of path: no unvisited way on")
	ErrNoBranch  = errors.New("no such branch here")
)

// apiImage is one image record of the Graph API.
type apiImage struct {
	ID           string   `json:"id"`
	Sequence     string   `json:"sequence"`
	CompassAngle *float64 `json:"compass_angle"`
	Geometry     struct {
		Coordinates [2]float64 `json:"coordinates"`
	} `json:"geometry"`
}

func (a apiImage) image() Image {
	return Image{
		ID: a.ID, Sequence: a.Sequence, Lon: a.Geometry.Coordinates[0], Lat: a.Geometry.Coordinates[1],
		CompassAngle: a.CompassAngle,
	}
}

// ImagesNear lists the images within radiusM meters of p.
func (c *Client) ImagesNear(ctx context.Context, token string, p Point, radiusM float64) ([]Image, error) {
	images, err := c.imagesAround(ctx, token, p, radiusM)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(images, func(im Image) bool { return DistanceM(p, Point{Lat: im.Lat, Lon: im.Lon}) > radiusM }), nil
}

// Image fetches one image's metadata, or ErrNoImagery when it does not exist.
func (c *Client) Image(ctx context.Context, token, id string) (Image, error) {
	body, err := c.get(ctx, fmt.Sprintf("%s/%s?fields=%s", c.BaseURL, url.PathEscape(id), imageFields), token, maxJSONBytes)
	if errors.Is(err, errNotFound) {
		return Image{}, ErrNoImagery
	}

	if err != nil {
		return Image{}, err
	}

	var a apiImage
	if err := json.Unmarshal(body, &a); err != nil || a.ID == "" {
		return Image{}, fmt.Errorf("%w: decode image", ErrUnreachable)
	}

	return a.image(), nil
}

// SequenceImages lists a sequence's images in capture order, or ErrNoImagery when it has none.
func (c *Client) SequenceImages(ctx context.Context, token, sequence string) ([]Image, error) {
	body, err := c.get(ctx, c.BaseURL+"/image_ids?sequence_id="+url.QueryEscape(sequence), token, maxJSONBytes)
	if errors.Is(err, errNotFound) {
		return nil, ErrNoImagery
	}

	if err != nil {
		return nil, err
	}

	var res struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("%w: decode sequence", ErrUnreachable)
	}

	if len(res.Data) == 0 {
		return nil, ErrNoImagery
	}

	ids := make([]string, len(res.Data))
	for i, d := range res.Data {
		ids[i] = d.ID
	}

	return c.imagesInOrder(ctx, token, ids)
}

// imagesInOrder fetches metadata for any number of images and returns it in the order of ids.
func (c *Client) imagesInOrder(ctx context.Context, token string, ids []string) ([]Image, error) {
	byID := make(map[string]Image, len(ids))

	for chunk := range slices.Chunk(ids, idBatch) {
		batch, err := c.imagesByID(ctx, token, chunk)
		if err != nil {
			return nil, err
		}

		for _, im := range batch {
			byID[im.ID] = im
		}
	}

	out := make([]Image, 0, len(ids))

	for _, id := range ids {
		if im, ok := byID[id]; ok {
			out = append(out, im)
		}
	}

	return out, nil
}

// imagesByID fetches metadata for up to idBatch images, in no particular order.
func (c *Client) imagesByID(ctx context.Context, token string, ids []string) ([]Image, error) {
	u := fmt.Sprintf("%s/images?fields=%s&limit=%d&image_ids=%s", c.BaseURL, imageFields, idBatch, url.QueryEscape(strings.Join(ids, ",")))

	b, err := c.get(ctx, u, token, maxJSONBytes)
	if err != nil {
		return nil, err
	}

	var res struct{ Data []apiImage }
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, fmt.Errorf("%w: decode sequence images", ErrUnreachable)
	}

	out := make([]Image, len(res.Data))
	for i, a := range res.Data {
		out[i] = a.image()
	}

	return out, nil
}

// PathImage is one step of a walk: the image, meters walked since the start, and whether it was walked against its
// sequence's capture direction.
type PathImage struct {
	Image
	CumM     float64
	Reversed bool
}

// Path is an ordered walk. Build it with Walker.Start and grow it with Walker.Next.
type Path struct {
	Images    []PathImage
	heading   *float64 // direction of travel into the first image, over its camera's; see Head
	visited   map[string]bool
	junctions []int       // indexes in Images where more than one way on existed
	pending   []PathImage // retrace steps still to hand out after a turn-around
}

// Head sets the direction of travel at the first image, in degrees clockwise from north, so the first step takes
// the way closest to it instead of the camera's heading.
func (p *Path) Head(deg float64) { p.heading = &deg }

// LengthM is the distance walked so far.
func (p *Path) LengthM() float64 { return p.Images[len(p.Images)-1].CumM }

func (p *Path) push(im PathImage) PathImage {
	last := p.Images[len(p.Images)-1]
	im.CumM = last.CumM + DistanceM(Point{Lat: last.Lat, Lon: last.Lon}, Point{Lat: im.Lat, Lon: im.Lon})
	p.Images = append(p.Images, im)
	p.visited[im.ID] = true

	return im
}

type sequence struct {
	images []Image
	index  map[string]int
}

// Walker builds paths over Mapillary's sequences. It caches sequences, so reuse one per walk. Not safe for
// concurrent use.
type Walker struct {
	c     *Client
	token string
	seqs  map[string]sequence
	near  map[string][]Image // ImagesNear results per image id
}

// NewWalker returns a Walker that calls the API with token.
func (c *Client) NewWalker(token string) *Walker {
	return &Walker{c: c, token: token, seqs: map[string]sequence{}, near: map[string][]Image{}}
}

// Start begins a path at the image with the given id.
func (w *Walker) Start(ctx context.Context, imageID string) (*Path, error) {
	im, err := w.c.Image(ctx, w.token, imageID)
	if err != nil {
		return nil, err
	}

	return &Path{Images: []PathImage{{Image: im}}, visited: map[string]bool{im.ID: true}}, nil
}

// Extend calls Next until the path is at least lengthM long. It returns ErrEndOfPath if the walk runs out first.
func (w *Walker) Extend(ctx context.Context, p *Path, lengthM float64) error {
	for p.LengthM() < lengthM {
		if _, err := w.Next(ctx, p, ""); err != nil {
			return err
		}
	}

	return nil
}

// Next appends and returns the next image. It stays on the current sequence unless a branch is clearly closer to
// the direction of travel (previous image to current image); branch, when set, is the sequence id to take instead.
// At a dead end it turns around: the following calls retrace the path to the last junction that still has an
// unvisited way on and take it; while retrace steps are pending, branch is ignored. With none left it returns
// ErrEndOfPath: Images is unchanged, but the exhausted junctions are forgotten.
func (w *Walker) Next(ctx context.Context, p *Path, branch string) (PathImage, error) {
	if len(p.pending) > 0 {
		next := p.pending[0]
		p.pending = p.pending[1:]

		return p.push(next), nil
	}

	last := len(p.Images) - 1

	cands, err := w.candidates(ctx, p, last)
	if err != nil {
		return PathImage{}, err
	}

	if len(cands) == 0 {
		return w.turnAround(ctx, p)
	}

	best, ok := pick(cands, branch)
	if !ok {
		return PathImage{}, fmt.Errorf("%w: %q", ErrNoBranch, branch)
	}

	if len(cands) > 1 {
		p.junctions = append(p.junctions, last)
	}

	return p.push(PathImage{Image: best.img, Reversed: best.reversed}), nil
}

// Branch is one way on from the path's last image, as shown to the walker at a junction.
type Branch struct {
	Sequence string  `json:"sequence"` // pass to Next to take this way
	ImageID  string  `json:"imageId"`  // the first image on it
	TurnDeg  float64 `json:"turnDeg"`  // off the direction of travel, negative left, positive right
	Default  bool    `json:"default"`  // the way Next takes when none is asked for
}

// Branches lists the ways on from the path's last image, left to right, when more than one sequence leads on;
// otherwise, and while a turn-around is retracing, it returns nil.
func (w *Walker) Branches(ctx context.Context, p *Path) ([]Branch, error) {
	if len(p.pending) > 0 {
		return nil, nil
	}

	last := len(p.Images) - 1

	cands, err := w.candidates(ctx, p, last)
	if err != nil {
		return nil, err
	}

	def, _ := pick(cands, "")
	here := Point{Lat: p.Images[last].Lat, Lon: p.Images[last].Lon}
	travel, known := travelBearing(p, last)

	var out []Branch

	for _, c := range cands {
		if slices.ContainsFunc(out, func(b Branch) bool { return b.Sequence == c.img.Sequence }) {
			continue
		}

		best, _ := pick(cands, c.img.Sequence)
		b := Branch{Sequence: best.img.Sequence, ImageID: best.img.ID, Default: best.img.Sequence == def.img.Sequence}

		if known {
			b.TurnDeg = math.Mod(Bearing(here, Point{Lat: best.img.Lat, Lon: best.img.Lon})-travel+540, 360) - 180
		}

		out = append(out, b)
	}

	if len(out) < 2 {
		return nil, nil
	}

	slices.SortFunc(out, func(a, b Branch) int { return cmp.Compare(a.TurnDeg, b.TurnDeg) })

	return out, nil
}

// turnAround retraces the path back to the latest junction with an unvisited way on.
// ponytail: a second dead end retraces through the first excursion too; prune it if paths get long.
func (w *Walker) turnAround(ctx context.Context, p *Path) (PathImage, error) {
	for len(p.junctions) > 0 {
		j := p.junctions[len(p.junctions)-1]

		cands, err := w.candidates(ctx, p, j)
		if err != nil {
			return PathImage{}, err
		}

		if len(cands) > 0 {
			for t := len(p.Images) - 2; t >= j; t-- {
				p.pending = append(p.pending, PathImage{Image: p.Images[t].Image, Reversed: !p.Images[t+1].Reversed})
			}

			return w.Next(ctx, p, "")
		}

		p.junctions = p.junctions[:len(p.junctions)-1]
	}

	return PathImage{}, ErrEndOfPath
}

type candidate struct {
	img      Image
	reversed bool
	same     bool
	diff     float64 // degrees off the direction of travel
}

// pick takes the candidate asked for by branch, else the one closest to straight ahead.
func pick(cands []candidate, branch string) (candidate, bool) {
	score := func(c candidate) float64 {
		if c.same {
			return c.diff - stayOnBiasDeg
		}

		return c.diff
	}

	var best candidate

	found := false

	for _, c := range cands {
		if branch != "" && c.img.Sequence != branch {
			continue
		}

		if !found || score(c) < score(best) {
			best, found = c, true
		}
	}

	return best, found
}

// candidates lists the unvisited images one step on from the image at idx, on its sequence and on every other
// sequence passing within junctionRadiusM.
func (w *Walker) candidates(ctx context.Context, p *Path, idx int) ([]candidate, error) {
	cur := p.Images[idx].Image
	here := Point{Lat: cur.Lat, Lon: cur.Lon}

	travel, known := travelBearing(p, idx)

	near, err := w.imagesNear(ctx, cur)
	if err != nil {
		return nil, err
	}

	var out []candidate

	for id, anchor := range anchors(cur, near) {
		sq, err := w.sequence(ctx, id)
		if err != nil {
			return nil, err
		}

		i, ok := sq.index[anchor.ID]
		if !ok {
			continue
		}

		for _, d := range []int{-1, 1} {
			if j := i + d; j >= 0 && j < len(sq.images) && !p.visited[sq.images[j].ID] {
				im := sq.images[j]

				out = append(out, candidate{
					img: im, reversed: d < 0, same: id == cur.Sequence,
					diff: offHeading(travel, known, here, im),
				})
			}
		}
	}

	// map order is random; keep ties deterministic
	slices.SortFunc(out, func(a, b candidate) int { return strings.Compare(a.img.ID, b.img.ID) })

	return out, nil
}

// offHeading is how far im lies off the direction of travel; without a heading every way is equally straight.
func offHeading(travel float64, known bool, here Point, im Image) float64 {
	if !known {
		return 0
	}

	return angleDiff(travel, Bearing(here, Point{Lat: im.Lat, Lon: im.Lon}))
}

// imagesNear is Client.ImagesNear within junctionRadiusM of cur, asked once per image.
func (w *Walker) imagesNear(ctx context.Context, cur Image) ([]Image, error) {
	if near, ok := w.near[cur.ID]; ok {
		return near, nil
	}

	near, err := w.c.ImagesNear(ctx, w.token, Point{Lat: cur.Lat, Lon: cur.Lon}, junctionRadiusM)
	if err != nil {
		return nil, err
	}

	w.near[cur.ID] = near

	return near, nil
}

// travelBearing is the direction of travel into the image at idx. For the first image it is the one Head set,
// else the camera heading, which may be unknown.
func travelBearing(p *Path, idx int) (float64, bool) {
	cur := p.Images[idx]
	if idx == 0 {
		if p.heading != nil {
			return *p.heading, true
		}

		if cur.CompassAngle == nil {
			return 0, false
		}

		return *cur.CompassAngle, true
	}

	prev := p.Images[idx-1]

	return Bearing(Point{Lat: prev.Lat, Lon: prev.Lon}, Point{Lat: cur.Lat, Lon: cur.Lon}), true
}

// anchors maps each sequence among the near images to its image closest to cur; cur anchors its own sequence.
func anchors(cur Image, near []Image) map[string]Image {
	here := Point{Lat: cur.Lat, Lon: cur.Lon}
	at := map[string]Image{cur.Sequence: cur}

	for _, im := range near {
		o, ok := at[im.Sequence]
		if im.Sequence != cur.Sequence && (!ok || DistanceM(here, Point{Lat: im.Lat, Lon: im.Lon}) < DistanceM(here, Point{Lat: o.Lat, Lon: o.Lon})) {
			at[im.Sequence] = im
		}
	}

	return at
}

func (w *Walker) sequence(ctx context.Context, id string) (sequence, error) {
	if sq, ok := w.seqs[id]; ok {
		return sq, nil
	}

	images, err := w.c.SequenceImages(ctx, w.token, id)
	if err != nil {
		return sequence{}, err
	}

	sq := sequence{images: images, index: make(map[string]int, len(images))}
	for i, im := range images {
		sq.index[im.ID] = i
	}

	w.seqs[id] = sq

	return sq, nil
}

// Bearing is the compass bearing from a to b in degrees [0, 360), flat-earth like DistanceM.
func Bearing(a, b Point) float64 {
	dy := b.Lat - a.Lat
	dx := (b.Lon - a.Lon) * math.Cos(a.Lat*math.Pi/180)

	return math.Mod(math.Atan2(dx, dy)*180/math.Pi+360, 360)
}

// angleDiff is the smallest angle between two bearings, in [0, 180].
func angleDiff(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 360)
	if d > 180 {
		d = 360 - d
	}

	return d
}

const maxImageBytes = 20 << 20

// ImageBytes downloads an image at Mapillary's 2048px size, or ErrNoImagery when it does not exist.
func (c *Client) ImageBytes(ctx context.Context, token, id string) ([]byte, error) {
	body, err := c.get(ctx, fmt.Sprintf("%s/%s?fields=thumb_2048_url", c.BaseURL, url.PathEscape(id)), token, maxJSONBytes)
	if errors.Is(err, errNotFound) {
		return nil, ErrNoImagery
	}

	if err != nil {
		return nil, err
	}

	var meta struct {
		URL string `json:"thumb_2048_url"`
	}

	if err := json.Unmarshal(body, &meta); err != nil || meta.URL == "" {
		return nil, ErrNoImagery
	}

	// The CDN link is already signed: the token stays with the Graph API.
	data, err := c.get(ctx, meta.URL, "", maxImageBytes)
	if errors.Is(err, errNotFound) {
		return nil, ErrNoImagery
	}

	if errors.Is(err, ErrInvalidToken) { // the CDN never saw the token, so the token isn't to blame
		return nil, fmt.Errorf("%w: image link refused", ErrUnreachable)
	}

	return data, err
}
