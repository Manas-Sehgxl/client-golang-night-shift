package casefile_repro

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/api"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestApiPrometheusV1ApiClientImplDoDropsTheRaw_2296(t *testing.T) {
	const body = "<html>Bad Gateway</html>"
	client, err := api.NewClient(api.Config{
		Address: "http://prometheus.invalid",
		RoundTripper: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/html"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    req,
			}, nil
		}),
	})
	if err != nil {
		t.Fatalf("create API client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		err        error
		panicValue interface{}
		returned   bool
	}
	done := make(chan result, 1)
	go func() {
		var r result
		defer func() {
			r.panicValue = recover()
			done <- r
		}()
		_, _, _, r.err = v1.NewAPI(client).Query(ctx, "up", time.Time{})
		r.returned = true
	}()

	select {
	case r := <-done:
		if !r.returned {
			t.Fatalf("API query did not return normally (panic: %v)", r.panicValue)
		}
		err = r.err
	case <-ctx.Done():
		t.Fatalf("API query timed out: %v", ctx.Err())
	}

	var apiErr *v1.Error
	if !errors.As(err, &apiErr) || apiErr == nil {
		t.Fatalf("expected *v1.Error for invalid JSON, got %T: %v", err, err)
	}
	if apiErr.Type != v1.ErrBadResponse {
		t.Fatalf("expected error type %q, got %q", v1.ErrBadResponse, apiErr.Type)
	}
	if apiErr.Detail == "" {
		t.Fatalf("CASEFILE_BUG: HTTP 200 with invalid JSON dropped the raw response body from Error.Detail; want %q, got %q", body, apiErr.Detail)
	}
	if apiErr.Detail != body {
		t.Fatalf("expected Error.Detail to equal %q, got %q", body, apiErr.Detail)
	}
}
