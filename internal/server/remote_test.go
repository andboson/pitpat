package server

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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
		req := httptest.NewRequestWithContext(t.Context(), c.method, c.path, strings.NewReader("{}"))
		req.Host = "localhost:8080"
		req.RemoteAddr = "192.168.1.5:1234"

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code, c.method+" "+c.path)
	}
}

func Test_Handler_remoteWithTheToken(t *testing.T) {
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(192, 168, 1, 5), Mask: net.CIDRMask(24, 32)}}, nil
	}

	t.Cleanup(func() { interfaceAddrs = net.InterfaceAddrs })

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

	for _, ok := range []string{`{"cmd":"start"}`, `{"cmd":"end"}`, `{"cmd":"reverse"}`, `{"cmd":"mode","value":"photo"}`, `{"cmd":"speed","value":"3"}`} {
		require.Equal(t, http.StatusNoContent, remoteDo(t, h, hostReq{http.MethodPost, url, "192.168.1.5:80", ok}).Code, ok)
		require.Contains(t, string(<-ch), "event: command")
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

func Test_loopbackOnly(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:8080": true, "[::1]:8080": true, "[::]:8080": false, "192.168.1.5:80": false, "": false} {
		req := httptest.NewRequestWithContext(context.WithValue(t.Context(), http.ServerContextKey, &http.Server{Addr: addr}), http.MethodGet, "/api/remote", nil)
		require.Equal(t, want, loopbackOnly(req), addr)

		if want {
			w := httptest.NewRecorder()
			newRemote(NewEvents()).show(w, req)
			require.Equal(t, http.StatusNotFound, w.Code)
			require.Contains(t, w.Body.String(), "no_lan")
		}
	}

	require.False(t, loopbackOnly(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)))
}
