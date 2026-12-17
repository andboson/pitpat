package web_test

import (
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/web"
)

func Test_roofHeight_overTheGround(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	src, err := fs.ReadFile(web.Static, "roof.js")
	require.NoError(t, err)

	// the lowest and highest ground under the building, its height and a storey's
	const cases = `
console.log(JSON.stringify([
  roofHeight(0, 0, 12, 3), // flat ground
  roofHeight(0, 0, 2.2, 3), // lower than a storey
  roofHeight(100, 101, 12, 3), // a gentle slope: measured from the lowest ground
  roofHeight(100, 112, 12, 3), // a steep one: a storey still shows
  roofHeight(100, 105, 2.2, 3), // and a low building shows whole
]));`

	cmd := exec.CommandContext(t.Context(), node, "--input-type=module")
	cmd.Stdin = strings.NewReader(string(src) + cases)

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
	require.JSONEq(t, `[12, 2.2, 112, 115, 107.2]`, string(out))
}

func Test_sampleSpan_keepsToGrid(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	src, err := fs.ReadFile(web.Static, "roof.js")
	require.NoError(t, err)

	// steps of one degree, and a grid of 11 by 21 samples with its south-west one at column 100, row 200
	const cases = `
const at = (lon, lat) => ({ lon, lat });
console.log(JSON.stringify([
  sampleSpan([at(102.5, 203.5), at(104.5, 205)], 1, 1, [100, 200], 11, 21), // inside the grid
  sampleSpan([at(-20000, -20000), at(20000, 20000)], 1, 1, [100, 200], 11, 21), // far larger than it
  sampleSpan([at(500, 205), at(600, 206)], 1, 1, [100, 200], 11, 21), // wholly east: the edge column
]));`

	cmd := exec.CommandContext(t.Context(), node, "--input-type=module")
	cmd.Stdin = strings.NewReader(string(src) + cases)

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
	require.JSONEq(t, `[[102, 105, 203, 205], [100, 110, 200, 220], [110, 110, 205, 206]]`, string(out))
}

func Test_plantTile_growsByTheMap(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	src, err := fs.ReadFile(web.Static, "plants.js")
	require.NoError(t, err)

	cases, err := os.ReadFile("testdata/plants_test.js")
	require.NoError(t, err)

	cmd := exec.CommandContext(t.Context(), node, "--input-type=module")
	cmd.Stdin = strings.NewReader(string(src) + string(cases))

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
}

func Test_water_overTheGround(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	src, err := fs.ReadFile(web.Static, "water.js")
	require.NoError(t, err)

	cases, err := os.ReadFile("testdata/water_test.js")
	require.NoError(t, err)

	cmd := exec.CommandContext(t.Context(), node, "--input-type=module")
	cmd.Stdin = strings.NewReader(string(src) + string(cases))

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
}
