//go:build linux

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const probe = `package main

import (
	"net"
	"os"
	"time"
)

func main() {
	switch os.Args[1] {
	case "dial":
		c, err := net.DialTimeout("tcp", os.Args[2], 5*time.Second)
		if err != nil {
			os.Exit(3)
		}
		c.Close()
	case "alloc":
		b := make([]byte, 512<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
	}
}
`

// runProbe creates and starts a container from body and returns its exit code.
func runProbe(t *testing.T, srv *httptest.Server, body string) int {
	t.Helper()
	resp, err := http.Post(srv.URL+"/containers/create", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var created struct{ Id string }
	json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if resp, err := http.Post(srv.URL+"/containers/"+created.Id+"/start", "", nil); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("start: %v %v", resp, err)
	}
	resp, err = http.Post(srv.URL+"/containers/"+created.Id+"/wait", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st struct{ StatusCode int }
	json.NewDecoder(resp.Body).Decode(&st)
	return st.StatusCode
}

func TestHostConfigLimitsAreHonored(t *testing.T) {
	storeImage(t, "test/probe:latest", probe)
	// The guest's loopback is its own, so it reaches the host on another address.
	var ip net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
			ip = n.IP
			break
		}
	}
	if ip == nil {
		t.Skip("no non-loopback IPv4 address")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	srv := httptest.NewServer(newDaemon(true).router())
	defer srv.Close()
	dial := `{"Image":"test/probe:latest","Entrypoint":["/app","dial","` + ln.Addr().String() + `"]`
	t.Run("network", func(t *testing.T) {
		if code := runProbe(t, srv, dial+`}`); code != 0 {
			t.Skipf("a networked guest cannot reach %s here (exit %d)", ip, code) // an egress policy may hold private addresses
		}
		if code := runProbe(t, srv, dial+`,"HostConfig":{"NetworkMode":"none"}}`); code == 0 {
			t.Error("a --network none container reached the host")
		}
	})
	alloc := `{"Image":"test/probe:latest","Entrypoint":["/app","alloc"]`
	if code := runProbe(t, srv, alloc+`}`); code != 0 {
		t.Fatalf("alloc with no limit: exit %d", code)
	}
	if code := runProbe(t, srv, alloc+`,"HostConfig":{"Memory":134217728}}`); code == 0 {
		t.Error("a --memory 128m container used 512 MiB")
	}
}

func TestAutoRemoveRemovesOnExit(t *testing.T) {
	storeImage(t, "test/probe:latest", probe)
	d := newDaemon(false)
	srv := httptest.NewServer(d.router())
	defer srv.Close()
	runProbe(t, srv, `{"Image":"test/probe:latest","Entrypoint":["/app","none"],"HostConfig":{"AutoRemove":true}}`)
	d.mu.Lock()
	n := len(d.conts)
	d.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d containers left after a --rm run ended", n)
	}
}
