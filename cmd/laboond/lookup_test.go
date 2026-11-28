package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func create(t *testing.T, h http.Handler, name string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/containers/create?name="+name, strings.NewReader(`{"Image":"alpine"}`)))
	return w
}

func TestCreateRejectsTakenAndBadNames(t *testing.T) {
	d := newDaemon(false)
	h := d.router()
	if w := create(t, h, "web"); w.Code != http.StatusCreated {
		t.Fatalf("first web: %d %s", w.Code, w.Body)
	}
	if w := create(t, h, "web"); w.Code != http.StatusConflict {
		t.Fatalf("second web: %d, want 409", w.Code)
	}
	if w := create(t, h, "a%2Fb"); w.Code != http.StatusBadRequest {
		t.Fatalf("name with a slash: %d, want 400", w.Code)
	}
}

func TestLookupAmbiguousPrefixMatchesNothing(t *testing.T) {
	d := newDaemon(false)
	for _, id := range []string{"ab01", "ab02", "cd03"} {
		c := newContainer(id)
		d.conts[id] = c
	}
	d.conts["cd03"].name = "ab"
	h := d.router()
	for path, want := range map[string]int{
		"/containers/a/json":    http.StatusNotFound, // two ids start with a
		"/containers/ab0/json":  http.StatusNotFound,
		"/containers/ab01/json": http.StatusOK,
		"/containers/ab/json":   http.StatusOK, // a name wins over a prefix
		"/containers/c/json":    http.StatusOK,
	} {
		for range 20 { // map order varies run to run
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != want {
				t.Fatalf("%s: %d, want %d", path, w.Code, want)
			}
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/containers/ab/json", nil))
	if !strings.Contains(w.Body.String(), `"Id":"cd03"`) {
		t.Fatalf("ab resolved to %s, want the container named ab", w.Body)
	}
}
