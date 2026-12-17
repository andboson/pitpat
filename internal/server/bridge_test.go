package server

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/osm/osmtest"
)

// The player keeps to a deck by the ids the path's steps and the mapped ways share.
func Test_Walk_generated_bridge(t *testing.T) {
	t.Cleanup(func() { clock = time.Now })

	bridge := osmtest.Way{Tags: map[string]string{"bridge": "yes"}, Nodes: []osmtest.Node{
		{ID: 1, At: osmtest.At(0, 0)}, {ID: 2, At: osmtest.At(100, 0)},
	}}
	e := newEnv(t, false, "", osmtest.Handler(bridge))
	start := osmtest.At(20, 0)

	begin := e.do(t, call{
		method: http.MethodPost, target: "/api/walk",
		body: fmt.Sprintf(`{"lat":%f,"lon":%f}`, start.Lat, start.Lon),
	})
	require.Contains(t, begin.Body.String(), `"bridge":1`)

	ways := e.do(t, call{method: http.MethodGet, target: fmt.Sprintf("/api/walk/ways?lat=%f&lon=%f", start.Lat, start.Lon)})
	require.Contains(t, ways.Body.String(), `"id":1,"bridge":"yes","widthM":2`)
}
