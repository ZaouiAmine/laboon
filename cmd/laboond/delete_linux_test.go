//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestForceDeleteKillsRun(t *testing.T) {
	storeImage(t, "test/sleeper:latest", "package main\nimport (\"fmt\"; \"time\")\nfunc main() { fmt.Println(\"up\"); time.Sleep(time.Hour) }\n")
	d := newDaemon(false)
	srv := httptest.NewServer(d.router())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/containers/create", "application/json", strings.NewReader(`{"Image":"test/sleeper:latest","Entrypoint":["/app"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var created struct{ Id string }
	json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	c := d.conts[created.Id]
	if c == nil {
		t.Fatalf("create: %s", resp.Status)
	}

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte("POST /containers/" + c.id + "/attach?stream=1&stdout=1 HTTP/1.1\r\nHost: x\r\n\r\n"))
	br := bufio.NewReader(conn)
	if r, err := http.ReadResponse(br, nil); err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("attach: %v %v", r, err)
	}
	if resp, err := http.Post(srv.URL+"/containers/"+c.id+"/start", "", nil); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("start: %v %v", resp, err)
	}
	var hdr [8]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		t.Fatalf("no output from the guest: %v", err)
	}

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/containers/"+c.id+"?force=1", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %v %v", resp, err)
	}
	select {
	case <-c.done:
	case <-time.After(30 * time.Second):
		t.Fatal("the run of a force-deleted container is still going")
	}
}
