package apps

import (
	"net/http/httptest"
	"testing"
)

func TestNASHost(t *testing.T) {
	for host, want := range map[string]string{
		"nas.local:8080":  "nas.local",
		"192.168.1.20":    "192.168.1.20",
		"[fd00::5]:8080":  "fd00::5",
		"127.0.0.1:8080":  "127.0.0.1", // demo: OpenHex and TrueNAS both local
		"localhost:8080":  "localhost",
		"bad host<>:8080": "",
	} {
		r := httptest.NewRequest("GET", "/api/apps", nil)
		r.Host = host
		if got := NASHost(r, nil); got != want {
			t.Errorf("NASHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestFixPortals(t *testing.T) {
	p := map[string]string{
		"Web UI": "http://0.0.0.0:30013/",
		"Admin":  "https://127.0.0.1:8443/admin",
		"Local":  "http://localhost:9000",
		"Other":  "http://192.168.1.9:8080/",
	}
	fixPortals(p, "nas.local")
	want := map[string]string{
		"Web UI": "http://nas.local:30013/",
		"Admin":  "https://nas.local:8443/admin",
		"Local":  "http://nas.local:9000",
		"Other":  "http://192.168.1.9:8080/",
	}
	for k, v := range want {
		if p[k] != v {
			t.Errorf("%s: %q, want %q", k, p[k], v)
		}
	}
	p = map[string]string{"Web UI": "http://0.0.0.0:1/"}
	fixPortals(p, "fd00::5")
	if p["Web UI"] != "http://[fd00::5]:1/" {
		t.Errorf("IPv6: %q", p["Web UI"])
	}
}
