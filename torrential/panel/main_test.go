package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

const supervisor = "172.30.32.2"

// engine is a stand-in for torrential that records what it was asked.
type engine struct {
	asked   []string
	headers []http.Header
	bodies  []string
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	e.asked = append(e.asked, r.Method+" "+r.URL.Path)
	e.headers = append(e.headers, r.Header.Clone())
	e.bodies = append(e.bodies, string(body))
	w.Header().Set("Content-Type", "application/json")
	switch r.Method + " " + r.URL.Path {
	case "GET /api/devices":
		_, _ = io.WriteString(w, `{"devices":[{"id":"280a1b42","name":"iPhone","added_at":1,"seen_at":2,"seen_from":"192.168.1.9"}],"offer":null,"unreachable":null}`)
	case "POST /api/devices/add":
		_, _ = io.WriteString(w, `{"devices":[],"offer":{"code":"123456","url":"http://homeassistant.local:47919/pair#123456","address":"http://homeassistant.local:47919","lan_address":null,"tailnet_address":null,"expires_at":9,"qr":["101"]},"unreachable":null}`)
	case "POST /api/devices/remove":
		if !strings.Contains(string(body), `"id":"280a1b42"`) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"no device 280a1b43"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"devices":[],"offer":null,"unreachable":null}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func setup(t *testing.T) (*server, *engine) {
	t.Helper()
	e := &engine{}
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	allow := []netip.Addr{netip.MustParseAddr(supervisor)}
	return newServer(ts.URL, allow, addresses("https://tv.example.com/", "homeassistant", "couch-potato", 47919)), e
}

func call(s *server, from, method, path, contentType, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = from + ":40000"
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestOnlyTheSupervisorGetsIn(t *testing.T) {
	s, e := setup(t)
	for _, from := range []string{"192.168.1.9", "127.0.0.1", "172.30.32.1", "[::1]"} {
		if w := call(s, from, "GET", "/api/devices", "", ""); w.Code != http.StatusForbidden {
			t.Errorf("from %s: got %d, want 403", from, w.Code)
		}
	}
	if w := call(s, "[::ffff:"+supervisor+"]", "GET", "/api/devices", "", ""); w.Code != http.StatusOK {
		t.Errorf("the Supervisor as an IPv4-mapped address: got %d, want 200", w.Code)
	}
	if len(e.asked) != 1 {
		t.Errorf("torrential was asked %v, want one request", e.asked)
	}
}

func TestDevicesCarryTheLinks(t *testing.T) {
	s, _ := setup(t)
	w := call(s, supervisor, "GET", "/api/devices", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body)
	}
	var got struct {
		Devices []map[string]any `json:"devices"`
		Links   []link           `json:"links"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Devices) != 1 {
		t.Errorf("devices: %v", got.Devices)
	}
	want := []link{
		{"Public address", "https://tv.example.com"},
		{"Home network", "http://homeassistant.local:47919"},
		{"Home network", "http://couch-potato.local:47919"},
	}
	if len(got.Links) != len(want) {
		t.Fatalf("links: %v, want %v", got.Links, want)
	}
	for i := range want {
		if got.Links[i] != want[i] {
			t.Errorf("link %d: %v, want %v", i, got.Links[i], want[i])
		}
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control: %q", w.Header().Get("Cache-Control"))
	}
}

func TestTheVisitorsHeadersStayHere(t *testing.T) {
	s, e := setup(t)
	call(s, supervisor, "POST", "/api/devices/add", "application/json", "{}",
		"X-Forwarded-For", "192.168.1.9, 172.30.32.2",
		"Cookie", "ingress_session=abc",
		"X-Remote-User-Name", "admin")
	if len(e.headers) != 1 {
		t.Fatalf("asked %v", e.asked)
	}
	for _, name := range []string{"X-Forwarded-For", "Cookie", "X-Remote-User-Name"} {
		if v := e.headers[0].Get(name); v != "" {
			t.Errorf("torrential got %s: %q; it would not take the request for its own machine", name, v)
		}
	}
	if e.headers[0].Get("Content-Type") != "application/json" {
		t.Errorf("torrential refuses a POST that isn't JSON; got %q", e.headers[0].Get("Content-Type"))
	}
}

func TestPostsMustBeJSON(t *testing.T) {
	s, e := setup(t)
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x"} {
		if w := call(s, supervisor, "POST", "/api/devices/add", contentType, "{}"); w.Code != http.StatusUnsupportedMediaType {
			t.Errorf("Content-Type %q: got %d, want 415", contentType, w.Code)
		}
	}
	if w := call(s, supervisor, "POST", "/api/devices/add", "application/json; charset=utf-8", "{}"); w.Code != http.StatusOK {
		t.Errorf("JSON with a charset: got %d, want 200", w.Code)
	}
	if len(e.asked) != 1 {
		t.Errorf("torrential was asked %v, want one request", e.asked)
	}
}

func TestRemove(t *testing.T) {
	s, e := setup(t)
	for _, body := range []string{`{"id":"../x"}`, `{"id":"280A1B42"}`, `{"id":""}`, `{}`, `not json`} {
		if w := call(s, supervisor, "POST", "/api/devices/remove", "application/json", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", body, w.Code)
		}
	}
	if len(e.asked) != 0 {
		t.Errorf("torrential was asked %v for bad ids", e.asked)
	}
	if w := call(s, supervisor, "POST", "/api/devices/remove", "application/json", `{"id":"280a1b42"}`); w.Code != http.StatusOK {
		t.Errorf("remove: got %d: %s", w.Code, w.Body)
	}
	if e.bodies[0] != `{"id":"280a1b42"}` {
		t.Errorf("torrential got %q", e.bodies[0])
	}
	w := call(s, supervisor, "POST", "/api/devices/remove", "application/json", `{"id":"280a1b43"}`)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no device 280a1b43") {
		t.Errorf("torrential's error is passed on: got %d %s", w.Code, w.Body)
	}
}

func TestEngineDown(t *testing.T) {
	allow := []netip.Addr{netip.MustParseAddr(supervisor)}
	s := newServer("http://127.0.0.1:1", allow, nil)
	w := call(s, supervisor, "GET", "/api/devices", "", "")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "isn't answering") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestThePage(t *testing.T) {
	s, _ := setup(t)
	for path, kind := range map[string]string{"/": "text/html", "/app.js": "javascript", "/style.css": "text/css"} {
		w := call(s, supervisor, "GET", path, "", "")
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), kind) {
			t.Errorf("%s: got %d %q", path, w.Code, w.Header().Get("Content-Type"))
		}
	}
	if w := call(s, supervisor, "GET", "/api/nope", "", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown API path: got %d", w.Code)
	}
	if w := call(s, supervisor, "DELETE", "/", "", ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: got %d", w.Code)
	}
}

func TestParseAllow(t *testing.T) {
	if _, err := parseAllow(""); err == nil {
		t.Error("an empty list is an error")
	}
	if _, err := parseAllow("172.30.32.2,nope"); err == nil {
		t.Error("a bad address is an error")
	}
	got, err := parseAllow(" 172.30.32.2 , ::ffff:127.0.0.1")
	if err != nil || len(got) != 2 || got[1] != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestBy(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("X-Remote-User-Name", "admin")
	r.Header.Set("X-Remote-User-Display-Name", "Ada\nLovelace")
	if got := by(r); got != " (asked by AdaLovelace)" {
		t.Errorf("got %q", got)
	}
}
