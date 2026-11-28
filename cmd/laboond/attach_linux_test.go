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
)

// TestAttachStreamsAfterStdinCloses attaches as docker run does with no -i:
// the client closes its writing half at once and still reads the output.
func TestAttachStreamsAfterStdinCloses(t *testing.T) {
	storeImage(t, "test/hello:latest", "package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"hello-out\") }\n")
	srv := httptest.NewServer(newDaemon(false).router())
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/containers/create", "application/json", strings.NewReader(`{"Image":"test/hello:latest","Entrypoint":["/app"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var created struct{ Id string }
	json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte("POST /containers/" + created.Id + "/attach?stream=1&stdout=1 HTTP/1.1\r\nHost: x\r\n\r\n"))
	br := bufio.NewReader(conn)
	if r, err := http.ReadResponse(br, nil); err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("attach: %v %v", r, err)
	}
	conn.(*net.TCPConn).CloseWrite()
	if resp, err := http.Post(srv.URL+"/containers/"+created.Id+"/start", "", nil); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("start: %v %v", resp, err)
	}
	out, _ := io.ReadAll(br)
	if !strings.Contains(string(out), "hello-out") {
		t.Fatalf("attach output %q, want hello-out", out)
	}
}
