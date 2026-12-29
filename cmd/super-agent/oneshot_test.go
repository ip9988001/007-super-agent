package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestExternalSchedulerEnabled(t *testing.T) {
	cases := map[string]bool{
		"":      false,
		"0":     false,
		"off":   false,
		"1":     true,
		"true":  true,
		"TRUE":  true,
		"yes":   true,
		" on ":  true,
		"false": false,
	}
	for v, want := range cases {
		t.Setenv("SUPER_AGENT_EXTERNAL_SCHEDULER", v)
		if got := externalSchedulerEnabled(); got != want {
			t.Fatalf("SUPER_AGENT_EXTERNAL_SCHEDULER=%q → %v, want %v", v, got, want)
		}
	}
	// 未设置时也必须为 false（默认保留进程内循环）。
	t.Setenv("SUPER_AGENT_EXTERNAL_SCHEDULER", "")
	if externalSchedulerEnabled() {
		t.Fatal("default must keep in-process scheduler")
	}
}

func TestProbeGateway(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sessions" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("[]"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer up.Close()
	u, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !probeGateway(u.Host) {
		t.Fatalf("probeGateway(%s) = false, want true", u.Host)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	du, _ := url.Parse(down.URL)
	down.Close()
	if probeGateway(du.Host) {
		t.Fatal("probeGateway on closed server = true, want false")
	}
	if probeGateway("not-a-host-port") {
		t.Fatal("probeGateway on bad addr = true, want false")
	}
}
