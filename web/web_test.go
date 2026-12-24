package web_test

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/walk"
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
	runNodeCases(t, "plants.js", "testdata/plants_test.js")
}

func Test_paintWater_keepsIslandsAndWaysDry(t *testing.T) {
	runNodeCases(t, "water.js", "testdata/water_test.js")
}

func Test_decks_bridges(t *testing.T) {
	runNodeCases(t, "bridge.js", "testdata/bridge_test.js")
}

// The Generated world draws the bridges as decks, keeps the walker's eye on them and says when it has the map ways.
func Test_world_bridges(t *testing.T) {
	src, err := fs.ReadFile(web.Static, "world.js")
	require.NoError(t, err)

	// The modules it imports can't load here; the cases stand in for them.
	script := regexp.MustCompile(`(?m)^import .*$`).ReplaceAllString(string(src), "")
	runScriptCases(t, strings.Replace(script, "export function", "function", 1), "testdata/world_test.js", "")
}

// The loader of a Generated walk hides the 3D view, which keeps its size and so goes on loading.
func Test_index_loaderHidesWorld(t *testing.T) {
	html, err := fs.ReadFile(web.Static, "index.html")
	require.NoError(t, err)

	require.Contains(t, string(html), "#player.generated.loading #world { visibility: hidden; }")
}

// Photo and Generated walks offer the switch between the photos and the 3D view; a Generated walk looks its photos up as it goes.
func Test_index_photoWalkSwitchesView(t *testing.T) {
	html, err := fs.ReadFile(web.Static, "index.html")
	require.NoError(t, err)

	require.Contains(t, string(html), `id="hud-view"`)
	require.Contains(t, string(html), "#player.opening:not(.generated) #world { visibility: hidden; }")

	js, err := fs.ReadFile(web.Static, "player.js")
	require.NoError(t, err)

	require.Contains(t, string(js), "viewBtn.hidden = trail")
	require.Contains(t, string(js), "/api/images/nearest")
}

// The 3D views keep up with the belt and lower their quality on a slow graphics chip.
func Test_pace_keepsUp(t *testing.T) {
	runNodeCases(t, "pace.js", "testdata/pace_test.js")
}

// The Trail is a walkable loop, and a lap is as long as the server's.
func Test_trailLand_walkable(t *testing.T) {
	src, err := fs.ReadFile(web.Static, "trail-land.js")
	require.NoError(t, err)
	require.Contains(t, string(src), fmt.Sprintf("export const LENGTH_M = %.0f;", walk.TrailM))

	runNodeCases(t, "trail-land.js", "testdata/trail-land_test.js")
}

// The canyon is a walkable loop as long as the lake's. Its land imports the lake's helpers, so it runs from files.
func Test_canyonLand_walkable(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"type":"module"}`), 0o600))

	for _, name := range []string{"trail-land.js", "canyon-land.js"} {
		src, err := fs.ReadFile(web.Static, name)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), src, 0o600))
	}

	cases, err := os.ReadFile("testdata/canyon-land_test.js")
	require.NoError(t, err)

	test := filepath.Join(dir, "test.js")
	require.NoError(t, os.WriteFile(test, cases, 0o600))

	out, err := exec.CommandContext(t.Context(), node, test).CombinedOutput() //nolint:gosec // G204: node and a temp file this test wrote.
	require.NoError(t, err, string(out))
}

// Every module of the page parses; nothing else here loads player.js or start.js, whose slip would stop every walk.
func Test_static_modulesParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	files, err := fs.Glob(web.Static, "*.js")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	for _, name := range files {
		t.Run(name, func(t *testing.T) {
			src, err := fs.ReadFile(web.Static, name)
			require.NoError(t, err)

			path := filepath.Join(t.TempDir(), name+".mjs")
			require.NoError(t, os.WriteFile(path, src, 0o600))

			out, err := exec.CommandContext(t.Context(), node, "--check", path).CombinedOutput() //nolint:gosec // G204: node and a temp file this test wrote.
			require.NoError(t, err, string(out))
		})
	}
}

// runNodeCases runs the cases against a static module with Node, when it is installed.
func runNodeCases(t *testing.T, module, casesFile string) {
	t.Helper()

	src, err := fs.ReadFile(web.Static, module)
	require.NoError(t, err)

	cases, err := os.ReadFile(casesFile)
	require.NoError(t, err)

	runNode(t, string(src)+string(cases))
}

// runNode runs an ES module with Node, when it is installed.
func runNode(t *testing.T, script string) {
	t.Helper()

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	cmd := exec.CommandContext(t.Context(), node, "--input-type=module")
	cmd.Stdin = strings.NewReader(script)

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
}

// Every History row, one saved before walks had a kind included, has a Continue button that opens the walk.
func Test_history_continue(t *testing.T) {
	runScriptCases(t, inlineScript(t, "history.html"), "testdata/history_test.js", "")
}

// A walk to continue starts once the app is shown, or at once when it already is, opens in the view of the kind it
// names and leaves the address. Without one (kind ""), nothing starts.
func Test_player_continue(t *testing.T) {
	src, err := fs.ReadFile(web.Static, "player.js")
	require.NoError(t, err)

	// The map library can't load here; the cases stand in for it.
	script := regexp.MustCompile(`(?m)^import .*$`).ReplaceAllString(string(src), "")

	for _, kind := range []string{"", "photo", "generated"} {
		for _, shown := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_shown_%t", kind, shown), func(t *testing.T) {
				consts := fmt.Sprintf("const KIND = '%s';\nconst APP_SHOWN = %t;\n", kind, shown)
				runScriptCases(t, script, "testdata/player_test.js", consts)
			})
		}
	}
}

// Without a token the setup page comes first, except to continue a Generated walk.
func Test_index_setupBeforeContinue(t *testing.T) {
	for _, kind := range []string{"", "photo", "generated"} {
		t.Run("kind_"+kind, func(t *testing.T) {
			runScriptCases(t, inlineScript(t, "index.html"), "testdata/index_test.js", "const KIND = '"+kind+"';\n")
		})
	}
}

// inlineScript is the body of the page's one inline <script>.
func inlineScript(t *testing.T, page string) string {
	t.Helper()

	html, err := fs.ReadFile(web.Static, page)
	require.NoError(t, err)

	_, rest, ok := strings.Cut(string(html), "<script>")
	require.True(t, ok)
	script, _, ok := strings.Cut(rest, "</script>")
	require.True(t, ok)

	return script
}

// runScriptCases runs a page's script between the two halves of the cases file, which stand in for the page and
// then check it; consts declares what the cases read.
func runScriptCases(t *testing.T, script, casesFile, consts string) {
	t.Helper()

	cases, err := os.ReadFile(casesFile) //nolint:gosec // G304: a testdata path the test names.
	require.NoError(t, err)

	// A Windows checkout may end lines with CRLF.
	stubs, checks, ok := strings.Cut(strings.ReplaceAll(string(cases), "\r\n", "\n"), "// PAGE\n")
	require.True(t, ok)

	runNode(t, consts+stubs+script+checks)
}
