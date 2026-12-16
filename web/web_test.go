package web_test

import (
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/web"
)

func Test_roofHeight(t *testing.T) {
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
