package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCreateBodyIsCapped(t *testing.T) {
	body := `{"Image":"alpine","Env":["` + strings.Repeat("A", maxCreateBody) + `"]}`
	w := httptest.NewRecorder()
	newDaemon(false).router().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/containers/create", strings.NewReader(body)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("create with a %d-byte body: %d, want 400", len(body), w.Code)
	}
}

func TestSlowHeadersAreDropped(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := newServer(newDaemon(false).router())
	go srv.Serve(ln)
	defer srv.Close()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte("GET /_ping HTTP/1.1\r\nHost: x\r\n")) // never finishes the headers
	conn.SetReadDeadline(time.Now().Add(srv.ReadHeaderTimeout + 5*time.Second))
	_, err = io.ReadAll(conn) // ends when the server closes the connection
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("a client that never finished its headers was kept")
	}
}
