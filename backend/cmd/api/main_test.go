package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunHealthcheck(t *testing.T) {
	cases := []struct {
		status int
		want   int
	}{
		{http.StatusOK, 0},
		{http.StatusServiceUnavailable, 1},
		{http.StatusInternalServerError, 1},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/health" {
				t.Errorf("probe path = %q, want /api/health", r.URL.Path)
			}
			w.WriteHeader(tc.status)
		}))
		if got := runHealthcheck(srv.URL); got != tc.want {
			t.Errorf("status %d -> exit %d, want %d", tc.status, got, tc.want)
		}
		srv.Close()
	}

	// 服务未监听 → 探针失败
	srv := httptest.NewServer(http.NotFoundHandler())
	closedURL := srv.URL
	srv.Close()
	if got := runHealthcheck(closedURL); got != 1 {
		t.Errorf("closed server -> exit %d, want 1", got)
	}
}
