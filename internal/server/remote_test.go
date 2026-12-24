package server

import (
	"bufio"
	"context"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/walk"
	"github.com/andboson/pitpat/web"
)

// hostReq is one request to a handler, as from host.
type hostReq struct{ method, target, host, body string }

func remoteDo(t *testing.T, h http.Handler, c hostReq) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), c.method, c.target, strings.NewReader(c.body))
	req.Host = c.host
	req.RemoteAddr = c.host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func Test_remote_guardNeedsTheToken(t *testing.T) {
	rm := newRemote(NewEvents())
	h := rm.guard(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	tok := rm.token
	require.Len(t, tok, 26)

	for name, q := range map[string]string{"missing": "", "wrong": "?t=nope", "empty": "?t=", "prefix": "?t=" + tok[:8]} {
		require.Equal(t, http.StatusForbidden, remoteDo(t, h, hostReq{http.MethodGet, "/remote" + q, "192.168.1.5:80", ""}).Code, name)
	}

	require.Equal(t, http.StatusNoContent, remoteDo(t, h, hostReq{http.MethodGet, "/remote?t=" + tok, "192.168.1.5:80", ""}).Code)

	// a page of another site can't use a leaked link
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/remote?t="+tok, nil)
	req.Host = "192.168.1.5:80"
	req.Header.Set("Origin", "http://evil.example")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)
}

func Test_remote_tokenIsNewEveryRun(t *testing.T) {
	a, b := newRemote(NewEvents()), newRemote(NewEvents())
	require.NotEqual(t, a.token, b.token)
}

func Test_Handler_lanHostOnlyReachesTheRemote(t *testing.T) {
	h := testHandler(NewEvents())

	const lan = "192.168.1.5:8080"

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/events"},
		{"GET", "/"},
		{"GET", "/index.html"},
		{"GET", "/remote.html"},
		{"POST", "/api/walk"},
		{"GET", "/api/walk/path"},
		{"POST", "/api/walk/end"},
		{"GET", "/api/walks"},
		{"GET", "/api/settings"},
		{"PUT", "/api/settings/token"},
		{"PUT", "/api/settings/units"},
		{"GET", "/api/places"},
		{"GET", "/api/tiles/1/1/1"},
		{"GET", "/img/x"},
		{"GET", "/api/remote"},
		{"GET", "/api/remote/qr.svg"},
		{"PUT", "/api/ui"},
	} {
		require.Equal(t, http.StatusForbidden, remoteDo(t, h, hostReq{c.method, c.path, lan, "{}"}).Code, c.method+" "+c.path)
	}

	// and the remote routes refuse it without the token
	for _, c := range []struct{ method, path string }{
		{"GET", "/remote"}, {"GET", "/api/remote/events"}, {"POST", "/api/remote/command"},
	} {
		require.Equal(t, http.StatusForbidden, remoteDo(t, h, hostReq{c.method, c.path, lan, `{"cmd":"end"}`}).Code, c.path)
	}
}

// A LAN peer can send any Host header; the peer's address is what says the request is local.
func Test_Handler_lanPeerWithALoopbackHost(t *testing.T) {
	h := testHandler(NewEvents())

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/events"},
		{"GET", "/"},
		{"GET", "/index.html"},
		{"POST", "/api/walk"},
		{"GET", "/api/walk/path"},
		{"GET", "/api/walk/ways"},
		{"GET", "/api/walk/cover"},
		{"GET", "/api/walk/buildings"},
		{"GET", "/api/walk/trees"},
		{"GET", "/api/walk/elevation"},
		{"POST", "/api/walk/choice"},
		{"POST", "/api/walk/end"},
		{"GET", "/api/walks"},
		{"GET", "/api/walks/x"},
		{"GET", "/api/settings"},
		{"PUT", "/api/settings/token"},
		{"PUT", "/api/settings/units"},
		{"GET", "/api/place"},
		{"GET", "/api/places"},
		{"GET", "/api/tiles/1/1/1"},
		{"GET", "/api/images/nearest"},
		{"GET", "/img/x"},
		{"GET", "/api/remote"},
		{"GET", "/api/remote/qr.svg"},
		{"PUT", "/api/ui"},
	} {
		// a broken guard lets /api/events stream: the timeout ends it so the status assertion fails at once
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		req := httptest.NewRequestWithContext(ctx, c.method, c.path, strings.NewReader("{}"))
		req.Host = "localhost:8080"
		req.RemoteAddr = "192.168.1.5:1234"

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		cancel()
		require.Equal(t, http.StatusForbidden, rec.Code, c.method+" "+c.path)
	}
}

// stubLAN gives the machine one private address for the test.
func stubLAN(t *testing.T) {
	t.Helper()

	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(192, 168, 1, 5), Mask: net.CIDRMask(24, 32)}}, nil
	}

	t.Cleanup(func() { interfaceAddrs = realInterfaceAddrs })
}

func Test_Handler_remoteWithTheToken(t *testing.T) {
	stubLAN(t)

	h := testHandler(NewEvents())

	const lan = "192.168.1.5:8080"

	// the local page learns the link; its token is the one the guard takes
	rec := remoteDo(t, h, hostReq{http.MethodGet, "/api/remote", "127.0.0.1:8080", ""})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Regexp(t, `"url":"http://[0-9.]+:8080/remote\?t=[A-Z2-7]{26}"`, rec.Body.String())
	tok := regexpToken(t, rec.Body.String())

	page := remoteDo(t, h, hostReq{http.MethodGet, "/remote?t=" + tok, lan, ""})
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), "pitpat remote")

	qr := remoteDo(t, h, hostReq{http.MethodGet, "/api/remote/qr.svg", "127.0.0.1:8080", ""})
	require.Equal(t, http.StatusOK, qr.Code)
	require.Equal(t, "image/svg+xml", qr.Header().Get("Content-Type"))
	require.True(t, strings.HasPrefix(qr.Body.String(), "<svg"))
}

func regexpToken(t *testing.T, body string) string {
	t.Helper()

	_, after, ok := strings.Cut(body, "?t=")
	require.True(t, ok)

	return after[:26]
}

func Test_remote_commandIsPassedToThePage(t *testing.T) {
	ev := NewEvents()
	rm := newRemote(ev)
	h := rm.guard(rm.command)
	ch, _ := ev.subscribe()
	url := "/api/remote/command?t=" + rm.token

	for _, ok := range []string{`{"cmd":"start"}`, `{"cmd":"end"}`, `{"cmd":"reverse"}`, `{"cmd":"mode","value":"photo","kind":"photo"}`, `{"cmd":"speed","value":"3"}`} {
		require.Equal(t, http.StatusNoContent, remoteDo(t, h, hostReq{http.MethodPost, url, "192.168.1.5:80", ok}).Code, ok)

		msg := string(<-ch)
		require.Contains(t, msg, "event: command")
		require.NotContains(t, msg, `"kind"`, "a phone doesn't say what the walk was")
	}

	for _, bad := range []string{`{"cmd":"rm"}`, `{"cmd":"mode","value":"x"}`, `{"cmd":"speed","value":"9"}`, `{"cmd":"end","value":"x"}`, `nope`} {
		require.Equal(t, http.StatusBadRequest, remoteDo(t, h, hostReq{http.MethodPost, url, "192.168.1.5:80", bad}).Code, bad)
	}

	require.Empty(t, ch)
}

func Test_remote_uiReachesTheStream(t *testing.T) {
	ev := NewEvents()
	rm := newRemote(ev)
	ch, _ := ev.subscribe()
	body := `{"mode":"generated","speedUp":2,"canStart":true,"speed":"3.0 km/h","pace":"20:00 /km","distance":"10 m","time":"0:05"}`

	require.Equal(t, http.StatusNoContent, remoteDo(t, http.HandlerFunc(rm.ui), hostReq{http.MethodPut, "/api/ui", "127.0.0.1:1", body}).Code)

	require.Equal(t, http.StatusNoContent, remoteDo(t, http.HandlerFunc(newRemote(NewEvents()).ui), hostReq{http.MethodPut, "/api/ui", "127.0.0.1:1", `{"mode":"trail","speedUp":1}`}).Code)

	select { // a connected phone is told at once
	case msg := <-ch:
		require.Contains(t, string(msg), "event: ui")
	case <-time.After(time.Second):
		t.Fatal("no ui event reached the stream")
	}

	require.Equal(t, http.StatusBadRequest, remoteDo(t, http.HandlerFunc(rm.ui), hostReq{http.MethodPut, "/api/ui", "127.0.0.1:1", `{"mode":"x","speedUp":1}`}).Code)
	require.Equal(t, http.StatusBadRequest, remoteDo(t, http.HandlerFunc(rm.ui), hostReq{http.MethodPut, "/api/ui", "127.0.0.1:1", `{"mode":"photo","speedUp":5}`}).Code)
	require.Equal(t, http.StatusBadRequest, remoteDo(t, http.HandlerFunc(rm.ui), hostReq{http.MethodPut, "/api/ui", "127.0.0.1:1", `{"mode":"photo","speedUp":0}`}).Code)

	// a phone that connects later still gets it
	_, snapshot := ev.subscribe()

	var got bool

	for _, m := range snapshot {
		if sc := bufio.NewScanner(strings.NewReader(string(m))); sc.Scan() && sc.Text() == "event: ui" {
			got = true
		}
	}

	require.True(t, got)
}

func Test_lanIP(t *testing.T) {
	ipnet := func(s string) net.Addr {
		ip, n, err := net.ParseCIDR(s)
		require.NoError(t, err)

		n.IP = ip

		return n
	}

	got, ok := lanIP([]net.Addr{ipnet("127.0.0.1/8"), ipnet("fe80::1/64"), ipnet("8.8.4.4/24"), ipnet("10.0.0.7/8"), ipnet("192.168.1.5/24")})
	require.True(t, ok)
	require.Equal(t, netip.MustParseAddr("10.0.0.7"), got)

	_, ok = lanIP([]net.Addr{ipnet("127.0.0.1/8"), ipnet("fe80::1/64"), ipnet("8.8.4.4/24"), &net.UnixAddr{}})
	require.False(t, ok)

	// a unique-local IPv6 address is private but is no IPv4 link
	_, ok = lanIP([]net.Addr{ipnet("fd00::5/64")})
	require.False(t, ok)

	// an IPv4-mapped IPv6 address is unmapped to its IPv4 form
	got, ok = lanIP([]net.Addr{&net.IPNet{IP: net.ParseIP("::ffff:192.168.1.9"), Mask: net.CIDRMask(64, 128)}})
	require.True(t, ok)
	require.Equal(t, netip.MustParseAddr("192.168.1.9"), got)
}

func Test_loopbackAddr(t *testing.T) {
	stubLAN(t)

	for addr, want := range map[string]bool{"127.0.0.1:8080": true, "[::1]:8080": true, "[::ffff:127.0.0.1]:8080": true, "[::]:8080": false, "192.168.1.5:80": false, "": false} {
		require.Equal(t, want, loopbackAddr(addr), addr)

		// with a LAN address to offer, only the loopback listener makes the link refuse
		req := httptest.NewRequestWithContext(context.WithValue(t.Context(), http.ServerContextKey, &http.Server{Addr: addr}), http.MethodGet, "/api/remote", nil)
		req.Host = "127.0.0.1:8080" // a Host that would give a link, so only the listen address can refuse it
		w := httptest.NewRecorder()
		newRemote(NewEvents()).show(w, req)

		if want {
			require.Equal(t, http.StatusNotFound, w.Code, addr)
			require.Contains(t, w.Body.String(), "no_lan")
		}
	}
}

// The phone lists the walks through its token; /api/walks stays out of the LAN's reach.
func Test_Handler_remoteWalkHistory(t *testing.T) {
	stubLAN(t)

	e := newWalkEnv(t, false)
	e.keep(t, walk.Generated, mapillary.Point{Lat: 1, Lon: 1}, mapillary.Point{Lat: 1.0001, Lon: 1})

	const lan = "192.168.1.5:8080"

	for name, q := range map[string]string{"missing": "", "wrong": "?t=nope"} {
		require.Equal(t, http.StatusForbidden, e.doFrom(t, lan, "/api/remote/walks"+q).Code, name)
	}

	for _, path := range []string{"/api/walks", "/api/walks/old", "/api/walks?t=nope"} {
		require.Equal(t, http.StatusForbidden, e.doFrom(t, lan, path).Code, path)
	}

	link := e.do(t, call{method: http.MethodGet, target: "/api/remote"}).Body.String()
	rec := e.doFrom(t, lan, "/api/remote/walks?t="+regexpToken(t, link))
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"units":"","walks":[{"id":"old","kind":"generated","start":"2026-12-01T09:00:00Z","place":"","lat":0,"lon":0,"distanceM":0,"movingS":0,"avgKmh":0}]}`, rec.Body.String())
}

// A phone continues only a walk the history holds, and the page gets the kind from the history, not from the phone.
func Test_Handler_remoteContinue(t *testing.T) {
	stubLAN(t)

	e := newWalkEnv(t, false)
	id, _ := e.keep(t, walk.Generated, mapillary.Point{Lat: 1, Lon: 1}, mapillary.Point{Lat: 1.0001, Lon: 1})
	link := e.do(t, call{method: http.MethodGet, target: "/api/remote"}).Body.String()
	tok := regexpToken(t, link)
	ch, _ := e.events.subscribe()
	post := func(target, body string) int {
		return remoteDo(t, e.h, hostReq{http.MethodPost, target, "192.168.1.5:8080", body}).Code
	}

	require.Equal(t, http.StatusBadRequest, post("/api/remote/command?t="+tok, `{"cmd":"continue","value":"nope"}`))
	require.Equal(t, http.StatusBadRequest, post("/api/remote/command?t="+tok, `{"cmd":"continue"}`))
	require.Equal(t, http.StatusForbidden, post("/api/remote/command?t=x", `{"cmd":"continue","value":"`+id+`"}`))
	require.Empty(t, ch)

	require.Equal(t, http.StatusNoContent, post("/api/remote/command?t="+tok, `{"cmd":"continue","value":"`+id+`","kind":"photo"}`))
	require.Contains(t, string(<-ch), `"cmd":"continue","value":"old","kind":"generated"`)
}

// The page asks for the history with its token and shows date, distance, time and pace.
func Test_remote_pageShowsTheHistory(t *testing.T) {
	html, err := fs.ReadFile(web.Static, "remote.html")
	require.NoError(t, err)

	for _, want := range []string{"/api/remote/walks?", "KM_PER_MILE", `id="history"`, "'continue'", "w.place", "toFixed(5)"} {
		require.Contains(t, string(html), want)
	}
}

// The pictures' route serves the trails the server knows from any host, and nothing else.
func Test_remote_trailPictures(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/remote/trails/{name}", newRemote(NewEvents()).picture)

	for name, want := range map[string]int{"lake": http.StatusOK, "canyon": http.StatusOK, "moon": http.StatusNotFound} {
		require.Equal(t, want, remoteDo(t, mux, hostReq{http.MethodGet, "/api/remote/trails/" + name, "192.168.1.5:1", ""}).Code, name)
	}
}

func Test_validCommand(t *testing.T) {
	for _, c := range [][2]string{
		{"start", ""},
		{"end", ""},
		{"reverse", ""},
		{"mode", "photo"},
		{"mode", "generated"},
		{"mode", "trail"},
		{"trail", "lake"},
		{"trail", "canyon"},
		{"speed", "1"},
		{"speed", "2"},
		{"speed", "3"},
		{"speed", "4"},
		{"continue", "2026-12-01T09-00-00"},
		{"turn", "seqB"},
	} {
		require.True(t, validCommand(c[0], c[1]), c[0]+" "+c[1])
	}

	for _, c := range [][2]string{
		{"", ""},
		{"nope", ""},
		{"start", "x"},
		{"end", "1"},
		{"mode", ""},
		{"mode", "x"},
		{"trail", ""},
		{"trail", "moon"},
		{"speed", ""},
		{"speed", "0"},
		{"speed", "5"},
		{"continue", ""},
		{"turn", ""},
	} {
		require.False(t, validCommand(c[0], c[1]), c[0]+" "+c[1])
	}
}

func Test_usableInterface(t *testing.T) {
	for name, want := range map[string]bool{"wlan0": true, "eth0": true, "en0": true, "docker0": false, "br-1a2b": false, "veth9": false, "virbr0": false, "vboxnet0": false, "vmnet8": false} {
		require.Equal(t, want, usableInterface(net.Interface{Name: name, Flags: net.FlagUp}), name)
	}

	require.False(t, usableInterface(net.Interface{Name: "wlan0"}), "down")
	require.False(t, usableInterface(net.Interface{Name: "lo", Flags: net.FlagUp | net.FlagLoopback}), "loopback")
}

type stringAddr string

func (a stringAddr) Network() string { return "tcp" }
func (a stringAddr) String() string  { return string(a) }

func Test_LANURL(t *testing.T) {
	stubLAN(t)

	got, ok := LANURL(&net.TCPAddr{IP: net.IPv6unspecified, Port: 8765})
	require.True(t, ok)
	require.Equal(t, "http://192.168.1.5:8765/", got) // no token

	got, ok = LANURL(&net.TCPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 8765})
	require.True(t, ok)
	require.Equal(t, "http://10.0.0.5:8765/", got) // the bound interface, not the first private one

	got, ok = LANURL(stringAddr("[::ffff:10.0.0.5]:8765")) // a mapped bind is shown in its IPv4 form
	require.True(t, ok)
	require.Equal(t, "http://10.0.0.5:8765/", got)

	_, ok = LANURL(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8765})
	require.False(t, ok)

	interfaceAddrs = func() ([]net.Addr, error) { return nil, nil }
	_, ok = LANURL(&net.TCPAddr{IP: net.IPv6unspecified, Port: 8765})
	require.False(t, ok)
}

func Test_remote_linkUsesTheBoundIP(t *testing.T) {
	stubLAN(t)

	ctx := context.WithValue(t.Context(), http.ServerContextKey, &http.Server{Addr: "10.0.0.5:8765"})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/remote", nil)
	req.Host = "127.0.0.1:8765"

	got, ok := (&remote{token: "TOK"}).link(req)
	require.True(t, ok)
	require.Equal(t, "http://10.0.0.5:8765/remote?t=TOK", got) // not the first private address

	ctx = context.WithValue(t.Context(), http.ServerContextKey, &http.Server{Addr: "[::ffff:10.0.0.5]:8765"})
	got, ok = (&remote{token: "TOK"}).link(req.WithContext(ctx))
	require.True(t, ok)
	require.Equal(t, "http://10.0.0.5:8765/remote?t=TOK", got) // a mapped bind is shown in its IPv4 form
}
