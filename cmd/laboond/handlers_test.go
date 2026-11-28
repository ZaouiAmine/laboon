package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// served counts handler returns, so a test sees a handler that never ends.
func served(h http.Handler, wg *sync.WaitGroup) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wg.Add(1)
		defer wg.Done()
		h.ServeHTTP(w, r)
	})
}

func waitGroup(t *testing.T, wg *sync.WaitGroup, what string) {
	t.Helper()
	ch := make(chan struct{})
	go func() { wg.Wait(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: the handler is still running", what)
	}
}

func createOne(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Post(url+"/containers/create", "application/json", strings.NewReader(`{"Image":"alpine"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var c struct{ Id string }
	json.NewDecoder(resp.Body).Decode(&c)
	return c.Id
}

func TestWaitEndsWhenTheClientLeaves(t *testing.T) {
	var wg sync.WaitGroup
	srv := httptest.NewServer(served(newDaemon(false).router(), &wg))
	id := createOne(t, srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/containers/"+id+"/wait", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	resp.Body.Close()
	waitGroup(t, &wg, "wait")
	srv.Close()
}

func TestAttachAndWaitEndWhenTheContainerIsRemoved(t *testing.T) {
	var wg sync.WaitGroup
	srv := httptest.NewServer(served(newDaemon(false).router(), &wg))
	id := createOne(t, srv.URL)
	for range 2 { // a second attach must not panic on the closed channel
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.Write([]byte("POST /containers/" + id + "/attach?stream=1&stdout=1 HTTP/1.1\r\nHost: x\r\n\r\n"))
		if _, err := http.ReadResponse(bufio.NewReader(conn), nil); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := http.Post(srv.URL+"/containers/"+id+"/wait", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/containers/"+id, nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %v %v", resp, err)
	}
	waitGroup(t, &wg, "attach and wait on a removed container")
	srv.Close()
}
