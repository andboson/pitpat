package gpx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test_Read_writtenTrack(t *testing.T) {
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	want := []Point{{51.5, -0.12, start}, {51.500012345, -0.12, start.Add(time.Second)}}

	var buf bytes.Buffer

	require.NoError(t, Write(&buf, "walk", want))

	got, err := Read(&buf)
	require.NoError(t, err)
	require.Equal(t, want, got)

	const (
		point = `<gpx xmlns="http://www.topografix.com/GPX/1/1"><trk><trkseg><trkpt lat="%s" lon="%s"><time>%s</time></trkpt></trkseg></trk></gpx>`
		when  = "2026-12-15T10:00:00Z"
	)

	for _, bad := range []string{
		"", "<gpx",
		fmt.Sprintf(point, "x", "0", when),
		fmt.Sprintf(point, "0", "x", when),
		fmt.Sprintf(point, "0", "0", "x"),
	} {
		_, err = Read(strings.NewReader(bad))
		require.Error(t, err, bad)
	}
}

func Test_Write(t *testing.T) {
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.FixedZone("x", 3600))

	var buf bytes.Buffer

	require.NoError(t, Write(&buf, "Morning <walk>", []Point{{51.5, -0.12, start}, {51.50001, -0.12, start.Add(time.Second)}}))

	var got struct {
		XMLName xml.Name
		Version string `xml:"version,attr"`
		Creator string `xml:"creator,attr"`
		Name    string `xml:"trk>name"`
		Pts     []struct {
			Lat  string `xml:"lat,attr"`
			Lon  string `xml:"lon,attr"`
			Time string `xml:"time"`
		} `xml:"trk>trkseg>trkpt"`
	}

	require.NoError(t, xml.Unmarshal(buf.Bytes(), &got))
	require.Equal(t, "http://www.topografix.com/GPX/1/1", got.XMLName.Space)
	require.Equal(t, "1.1", got.Version)
	require.Equal(t, Creator, got.Creator)
	require.Equal(t, "Morning <walk>", got.Name)
	require.Len(t, got.Pts, 2)
	require.Equal(t, "51.5", got.Pts[0].Lat)
	require.Equal(t, "-0.12", got.Pts[0].Lon)
	require.Equal(t, "2026-12-15T09:00:00Z", got.Pts[0].Time)
	require.Equal(t, "2026-12-15T09:00:01Z", got.Pts[1].Time)
}
