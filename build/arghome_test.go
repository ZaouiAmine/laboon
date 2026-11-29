//go:build linux

package build

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/tarball"

	"github.com/samyfodil/laboon/oci"
)

// TestBuildArgsAndHome builds a Dockerfile using ARG before FROM, in a stage
// (several per line, quoted, overridden and supplied by --build-arg), and
// checks that RUN sees the values while the image config keeps none of them;
// and that RUN runs as the USER, with HOME from its passwd entry unless ENV
// sets it.
func TestBuildArgsAndHome(t *testing.T) {
	ctx := context.Background()
	if _, err := oci.Pull(ctx, "alpine:3.20", oci.Options{}); err != nil {
		t.Fatalf("base image: %v", err)
	}
	df := `ARG BASE=alpine:3.20
ARG GLOBAL=g
FROM ${BASE}
ARG MSG="hello world" N=1
ARG GLOBAL
ARG FROMCLI
ARG LATER=${N}-later
ENV KEEP=$N
RUN printf '%s|%s|%s|%s|%s\n' "$MSG" "$N" "$GLOBAL" "$FROMCLI" "$LATER" > /args.txt
ARG NODEF SQ='$N'
RUN printf '%s|%s\n' "${NODEF-UNSET}" "$SQ" > /unset.txt
RUN printf '%s\n' "$HOME" > /home-root.txt
RUN adduser -D -h /srv/apphome app
USER app
RUN printf '%s\n' "$HOME" > /tmp/home-app.txt
RUN mkdir "$HOME/.cache" && echo "$(id -u) $(stat -c %u "$HOME/.cache")" > /tmp/uid-app.txt
USER 4242
RUN printf '%s\n' "$HOME" > /tmp/home-uid.txt && id -u > /tmp/uid-num.txt
ENV HOME=/custom
RUN printf '%s\n' "$HOME" > /tmp/home-env.txt
`
	out := t.TempDir() + "/image.tar"
	if _, err := Build(ctx, strings.NewReader(df), Options{
		Tag: "laboon-test:arghome", Output: out,
		BuildArgs: map[string]string{"N": "7", "FROMCLI": "cli", "UNDECLARED": "x"},
	}); err != nil {
		t.Fatal(err)
	}
	ref, err := name.NewTag("laboon-test:arghome")
	if err != nil {
		t.Fatal(err)
	}
	img, err := tarball.ImageFromPath(out, &ref)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		"args.txt":         "hello world|7|g|cli|7-later",
		"unset.txt":        "UNSET|$N",
		"home-root.txt":    "/root",
		"tmp/home-app.txt": "/srv/apphome",
		"tmp/home-uid.txt": "/",
		"tmp/uid-app.txt":  "1000 1000",
		"tmp/uid-num.txt":  "4242",
		"tmp/home-env.txt": "/custom",
	} {
		if got := strings.TrimSpace(fileBody(t, img, file)); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
	cf, err := img.ConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	if !has(cf.Config.Env, "KEEP=7") {
		t.Errorf("Env %v lacks KEEP=7 (an ENV from an ARG persists)", cf.Config.Env)
	}
	for _, e := range cf.Config.Env {
		k, _, _ := strings.Cut(e, "=")
		switch k {
		case "MSG", "N", "GLOBAL", "FROMCLI", "LATER", "UNDECLARED", "NODEF", "SQ":
			t.Errorf("ARG %s persisted into the image Env: %v", k, cf.Config.Env)
		}
	}
	if !has(cf.Config.Env, "HOME=/custom") || has(cf.Config.Env, "HOME=/root") {
		t.Errorf("Env %v: only the ENV-set HOME belongs in the image", cf.Config.Env)
	}
}

// TestBuildHomeUnknownUser checks that a RUN under a USER the image has no
// passwd entry for fails, as docker's does.
func TestBuildHomeUnknownUser(t *testing.T) {
	ctx := context.Background()
	if _, err := oci.Pull(ctx, "alpine:3.20", oci.Options{}); err != nil {
		t.Fatalf("base image: %v", err)
	}
	df := "FROM alpine:3.20\nUSER ghost\nRUN true\n"
	_, err := Build(ctx, strings.NewReader(df), Options{Tag: "laboon-test:ghost", Output: t.TempDir() + "/image.tar"})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("Build err = %v, want an unknown-user error", err)
	}
}
