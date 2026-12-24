package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/skip2/go-qrcode"

	"github.com/andboson/pitpat/internal/walk"
	"github.com/andboson/pitpat/web"
)

type remote struct {
	token  string
	events *Events
	// kindOf finds a saved walk and gives its kind (empty in an entry saved before there were two).
	kindOf func(id string) (kind string, ok bool)
}

// interfaceAddrs lists the addresses of the machine's real network interfaces; tests replace it.
var interfaceAddrs = realInterfaceAddrs

// virtualPrefixes name the interfaces of containers and VMs, whose addresses no phone can reach.
var virtualPrefixes = []string{"docker", "br-", "veth", "virbr", "vboxnet", "vmnet"}

// usableInterface reports whether a phone could reach the machine through ifc: up, not loopback, not virtual.
func usableInterface(ifc net.Interface) bool {
	if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
		return false
	}

	for _, p := range virtualPrefixes {
		if strings.HasPrefix(ifc.Name, p) {
			return false
		}
	}

	return true
}

func realInterfaceAddrs() ([]net.Addr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}

	var all []net.Addr

	for _, ifc := range ifaces {
		if !usableInterface(ifc) {
			continue
		}

		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}

		all = append(all, addrs...)
	}

	return all, nil
}

// newRemote makes the token for this run.
func newRemote(events *Events) *remote {
	return &remote{token: rand.Text(), events: events}
}

// guard lets a request through only with this run's token in the t parameter, from any Host.
func (r *remote) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		got := req.URL.Query().Get("t")
		if subtle.ConstantTimeCompare([]byte(got), []byte(r.token)) != 1 || !originMatches(req) {
			http.Error(w, "forbidden", http.StatusForbidden)

			return
		}

		next(w, req)
	}
}

// page answers GET /remote: the phone's control page.
func (r *remote) page(w http.ResponseWriter, req *http.Request) {
	http.ServeFileFS(w, req, web.Static, "remote.html")
}

// link is the address a phone opens, or false when the app can't be reached from a phone.
func (r *remote) link(req *http.Request) (string, bool) {
	listen := ""
	if srv, ok := req.Context().Value(http.ServerContextKey).(*http.Server); ok {
		listen = srv.Addr
	}

	ip, ok := phoneIP(listen)
	if !ok {
		return "", false
	}

	_, port, err := net.SplitHostPort(req.Host)
	if err != nil {
		return "", false
	}

	u := url.URL{Scheme: "http", Host: net.JoinHostPort(ip.String(), port), Path: "/remote", RawQuery: url.Values{"t": {r.token}}.Encode()}

	return u.String(), true
}

// phoneIP is the address a phone reaches the app at, for a host:port listen address: the bound IP when it is a
// specific one, else the first private IPv4 address. It is false for a loopback-only bind or when the machine has no
// private IPv4 address. An address that doesn't parse (or is empty) counts as a wildcard bind.
func phoneIP(listen string) (netip.Addr, bool) {
	if loopbackAddr(listen) {
		return netip.Addr{}, false
	}

	if host, _, err := net.SplitHostPort(listen); err == nil {
		if ip, err := netip.ParseAddr(host); err == nil && !ip.IsUnspecified() {
			return ip.Unmap(), true
		}
	}

	addrs, err := interfaceAddrs()
	if err != nil {
		slog.Warn("couldn't list the network addresses", "err", err)

		return netip.Addr{}, false
	}

	return lanIP(addrs)
}

// loopbackAddr reports whether a host:port listen address is a loopback one.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}

	ip, err := netip.ParseAddr(host)

	return err == nil && ip.Unmap().IsLoopback()
}

// LANURL is the address a phone reaches the app at, without the token, for the startup log. It is the bound address
// when the app listens on a specific one, else the first private IPv4 address. It is false when the app listens on
// loopback only or the machine has no private IPv4 address.
func LANURL(listen net.Addr) (string, bool) {
	ip, ok := phoneIP(listen.String())
	if !ok {
		return "", false
	}

	_, port, err := net.SplitHostPort(listen.String())
	if err != nil {
		return "", false
	}

	return "http://" + net.JoinHostPort(ip.String(), port) + "/", true
}

// lanIP picks the first private IPv4 address.
func lanIP(addrs []net.Addr) (netip.Addr, bool) {
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}

		if ip, ok := netip.AddrFromSlice(n.IP); ok && ip.Unmap().Is4() && ip.IsPrivate() {
			return ip.Unmap(), true
		}
	}

	return netip.Addr{}, false
}

// show answers GET /api/remote with the link, or 404 no_lan.
func (r *remote) show(w http.ResponseWriter, req *http.Request) {
	link, ok := r.link(req)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_lan"})

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}

// qr answers GET /api/remote/qr.svg with the link as a QR code, or 404.
func (r *remote) qr(w http.ResponseWriter, req *http.Request) {
	link, ok := r.link(req)
	if !ok {
		http.NotFound(w, req)

		return
	}

	code, err := qrcode.New(link, qrcode.Medium)
	if err != nil {
		slog.Error("couldn't make the QR code", "err", err)
		http.Error(w, "qr failed", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg(code.Bitmap())))
}

// svg draws the modules as one path of unit squares, dark on white.
func svg(modules [][]bool) string {
	var b strings.Builder

	n := len(modules)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %[1]d %[1]d" shape-rendering="crispEdges">`, n)
	fmt.Fprintf(&b, `<rect width="%[1]d" height="%[1]d" fill="#fff"/><path fill="#000" d="`, n)

	for y, row := range modules {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
			}
		}
	}

	b.WriteString(`"/></svg>`)

	return b.String()
}

// picture answers GET /api/remote/trails/{name}: a trail's small picture, which the LAN can't have from the static files.
func (r *remote) picture(w http.ResponseWriter, req *http.Request) {
	name := req.PathValue("name")
	if !slices.Contains(walk.Trails, name) {
		http.NotFound(w, req)

		return
	}

	http.ServeFileFS(w, req, web.Static, "trails/"+name+".webp")
}

// command answers POST /api/remote/command: it passes mode, trail, start, end, reverse, speed, turn and continue on to the main page.
func (r *remote) command(w http.ResponseWriter, req *http.Request) {
	var c struct {
		Cmd   string `json:"cmd"`
		Value string `json:"value,omitempty"`
		Kind  string `json:"kind,omitempty"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxBody)).Decode(&c); err != nil || !validCommand(c.Cmd, c.Value) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	c.Kind = "" // a phone doesn't say what the walk was: the history does

	if c.Cmd == "continue" {
		kind, ok := r.kindOf(c.Value)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

			return
		}

		c.Kind = kind
	}

	r.events.notify("command", c)
	w.WriteHeader(http.StatusNoContent)
}

// validMode reports whether mode is a choice on the start screen: a kind of walk.
func validMode(mode string) bool {
	return slices.Contains([]walk.Kind{walk.Photo, walk.Generated, walk.Trail}, walk.Kind(mode))
}

func validCommand(cmd, value string) bool {
	switch cmd {
	case "start", "end", "reverse":
		return value == ""
	case "mode":
		return validMode(value)
	case "trail":
		return slices.Contains(walk.Trails, value)
	case "continue", "turn":
		return value != "" // the id is checked against the history, the branch against the junction on the main page
	case "speed":
		return value == "1" || value == "2" || value == "3" || value == "4"
	}

	return false
}

// turn is one way on at a junction, as the phone lists it.
type turn struct {
	Branch string `json:"branch"`
	Label  string `json:"label"`
	Picked bool   `json:"picked"`
}

// ui answers PUT /api/ui: the main page tells what it shows, for the phone to show too.
func (r *remote) ui(w http.ResponseWriter, req *http.Request) {
	var s struct {
		Mode     string `json:"mode"`
		Trail    string `json:"trail"` // the one picked or being walked
		SpeedUp  int    `json:"speedUp"`
		CanStart bool   `json:"canStart"`
		Speed    string `json:"speed"`
		Pace     string `json:"pace"`
		Distance string `json:"distance"`
		Time     string `json:"time"`
		Turns    []turn `json:"turns"`
	}

	err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxBody)).Decode(&s)
	if err != nil || !validMode(s.Mode) || (s.Trail != "" && !validCommand("trail", s.Trail)) || s.SpeedUp < 1 || s.SpeedUp > 4 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	r.events.setUI(encode("ui", s))
	w.WriteHeader(http.StatusNoContent)
}
