// torrential-panel is the app's page in Home Assistant (Ingress): it shows a
// pairing code with its QR code, makes a new one, and lists and removes the
// paired devices, so none of that needs a restart or a shell.
//
// Only the machine torrential runs on may add or remove devices. torrential
// takes a request from 127.0.0.1 that has no X-Forwarded-For for that machine,
// so this server asks it over loopback and sends none of the visitor's
// headers. Whoever reaches this server can therefore manage devices, so it
//
//   - listens on Home Assistant's internal network only (run.sh passes the
//     Supervisor bridge's address), not on the home network;
//   - answers only the Supervisor's Ingress proxy (--allow), which lets in
//     Home Assistant users who are logged in, and only administrators unless
//     panel_admin is turned off;
//   - takes POSTs with a JSON body only, so another website can't send one
//     from a visitor's browser without a CORS preflight, which it never gets.
//
// Usage: torrential-panel --listen ADDR:PORT --allow IP[,IP...] [--engine URL]
//
//	[--domain URL] [--mdns NAME] [--port PORT]
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"
)

//go:embed static
var static embed.FS

// The engine's answers are small JSON documents; anything bigger is not one.
const maxBody = 1 << 20

var deviceID = regexp.MustCompile(`^[0-9a-f]{8}$`)

func logf(format string, args ...any) {
	fmt.Printf("[panel] "+format+"\n", args...)
}

// link is an address torrential answers at, as the page lists it.
type link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type server struct {
	engine string // base URL of torrential, on loopback
	allow  []netip.Addr
	links  []link
	client *http.Client
	files  http.Handler
}

func newServer(engine string, allow []netip.Addr, links []link) *server {
	sub, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	return &server{
		engine: strings.TrimSuffix(engine, "/"),
		allow:  allow,
		links:  links,
		client: &http.Client{Timeout: 15 * time.Second},
		files:  http.FileServer(http.FS(sub)),
	}
}

// addresses lists where torrential answers, for the "Open torrential" links.
func addresses(domain, hostname, mdns string, port int) []link {
	var links []link
	if domain != "" {
		links = append(links, link{"Public address", strings.TrimSuffix(domain, "/")})
	}
	if hostname != "" {
		links = append(links, link{"Home network", fmt.Sprintf("http://%s.local:%d", hostname, port)})
	}
	if mdns != "" && mdns != hostname {
		links = append(links, link{"Home network", fmt.Sprintf("http://%s.local:%d", mdns, port)})
	}
	return links
}

func (s *server) allowed(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, a := range s.allow {
		if a == ip {
			return true
		}
	}
	return false
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(r.RemoteAddr) {
		http.Error(w, "Open this page from Home Assistant: Settings → Apps → torrential → Open Web UI.", http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// Home Assistant shows the page in a frame of its own; no other site may.
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")

	switch {
	case r.URL.Path == "/api/devices" && r.Method == http.MethodGet:
		s.devices(w)
	case r.URL.Path == "/api/devices/add" && r.Method == http.MethodPost:
		if s.json(w, r, nil) {
			s.add(w, r)
		}
	case r.URL.Path == "/api/devices/remove" && r.Method == http.MethodPost:
		var body struct {
			ID string `json:"id"`
		}
		if s.json(w, r, &body) {
			s.remove(w, r, body.ID)
		}
	case strings.HasPrefix(r.URL.Path, "/api/"):
		fail(w, http.StatusNotFound, "no such request")
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		s.files.ServeHTTP(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// json checks that a POST carries a JSON body, and reads it into v.
func (s *server) json(w http.ResponseWriter, r *http.Request, v any) bool {
	kind, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	if strings.TrimSpace(strings.ToLower(kind)) != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "send JSON")
		return false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		fail(w, http.StatusBadRequest, "could not read the request")
		return false
	}
	if v != nil {
		if err := json.Unmarshal(body, v); err != nil {
			fail(w, http.StatusBadRequest, "the request is not valid JSON")
			return false
		}
	}
	return true
}

// devices answers with torrential's device list and open code, plus the
// addresses it answers at.
func (s *server) devices(w http.ResponseWriter) {
	status, body, err := s.ask(http.MethodGet, "/api/devices", nil)
	if err != nil {
		unreachable(w, err)
		return
	}
	if status != http.StatusOK {
		relay(w, status, body)
		return
	}
	var list map[string]json.RawMessage
	if err := json.Unmarshal(body, &list); err != nil {
		fail(w, http.StatusBadGateway, "torrential's device list is not JSON")
		return
	}
	links, _ := json.Marshal(s.links)
	list["links"] = links
	out, _ := json.Marshal(list)
	relay(w, http.StatusOK, out)
}

func (s *server) add(w http.ResponseWriter, r *http.Request) {
	status, body, err := s.ask(http.MethodPost, "/api/devices/add", []byte("{}"))
	if err != nil {
		unreachable(w, err)
		return
	}
	if status == http.StatusOK {
		logf("made a pairing code%s", by(r))
	}
	relay(w, status, body)
}

func (s *server) remove(w http.ResponseWriter, r *http.Request, id string) {
	if !deviceID.MatchString(id) {
		fail(w, http.StatusBadRequest, "a device id is eight hex digits")
		return
	}
	payload, _ := json.Marshal(map[string]string{"id": id})
	status, body, err := s.ask(http.MethodPost, "/api/devices/remove", payload)
	if err != nil {
		unreachable(w, err)
		return
	}
	if status == http.StatusOK {
		logf("removed device %s%s", id, by(r))
	}
	relay(w, status, body)
}

// by names the Home Assistant user the Supervisor says sent the request.
func by(r *http.Request) string {
	for _, header := range []string{"X-Remote-User-Display-Name", "X-Remote-User-Name"} {
		if name := strings.TrimSpace(r.Header.Get(header)); name != "" {
			return fmt.Sprintf(" (asked by %s)", strings.Map(printable, name))
		}
	}
	return ""
}

func printable(r rune) rune {
	if r < ' ' || r == 0x7f {
		return -1
	}
	return r
}

// ask sends one request to torrential over loopback, with none of the
// visitor's headers, so that torrential takes it for its own machine.
func (s *server) ask(method, path string, body []byte) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, s.engine+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return 0, nil, err
	}
	return res.StatusCode, answer, nil
}

// relay passes torrential's answer on. Its errors are JSON with a message
// the page shows; anything else becomes one.
func relay(w http.ResponseWriter, status int, body []byte) {
	if !json.Valid(body) {
		fail(w, http.StatusBadGateway, fmt.Sprintf("torrential answered %d", status))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func unreachable(w http.ResponseWriter, err error) {
	logf("torrential did not answer: %v", err)
	fail(w, http.StatusBadGateway, "torrential isn't answering yet. If the app just started, wait a moment; otherwise see the Log tab")
}

func fail(w http.ResponseWriter, status int, message string) {
	body, _ := json.Marshal(map[string]map[string]string{"error": {"message": message}})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func parseAllow(list string) ([]netip.Addr, error) {
	var allow []netip.Addr
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		ip, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("--allow: %q is not an IP address", item)
		}
		allow = append(allow, ip.Unmap())
	}
	if len(allow) == 0 {
		return nil, errors.New("--allow names no address")
	}
	return allow, nil
}

func main() {
	listen := flag.String("listen", "", "address and port to listen on")
	allowList := flag.String("allow", "", "comma-separated IPs allowed to connect (the Supervisor's)")
	engine := flag.String("engine", "http://127.0.0.1:47919", "torrential's address on loopback")
	domain := flag.String("domain", "", "torrential's public address, if any")
	mdns := flag.String("mdns", "", "the extra .local name, if any")
	port := flag.Int("port", 47919, "torrential's port, for the links")
	flag.Parse()

	if *listen == "" {
		fmt.Fprintln(os.Stderr, "[panel] --listen is required")
		os.Exit(2)
	}
	allow, err := parseAllow(*allowList)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[panel]", err)
		os.Exit(2)
	}
	hostname, _ := os.Hostname()
	s := newServer(*engine, allow, addresses(*domain, hostname, *mdns, *port))

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[panel] could not listen on %s, so the torrential page in Home Assistant won't open: %v\n", *listen, err)
		os.Exit(1)
	}
	logf("the torrential page in Home Assistant is ready (Open Web UI)")
	srv := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "[panel]", err)
		os.Exit(1)
	}
}
