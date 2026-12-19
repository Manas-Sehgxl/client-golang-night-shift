package v1_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
)

const responseBody = "<html>Bad Gateway</html>"

type htmlClient struct{}

func (htmlClient) URL(path string, _ map[string]string) *url.URL {
	return &url.URL{Scheme: "http", Host: "prometheus.invalid", Path: path}
}

func (htmlClient) Do(context.Context, *http.Request) (*http.Response, []byte, error) {
	return &http.Response{StatusCode: http.StatusOK}, []byte(responseBody), nil
}

func TestApiPrometheusV1ApiClientImplDoDropsTheRaw_2296(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	type result struct {
		err        error
		panicValue any
	}
	done := make(chan result, 1)
	go func() {
		var r result
		defer func() {
			r.panicValue = recover()
			done <- r
		}()
		_, r.err = v1.NewAPI(htmlClient{}).Config(ctx)
	}()

	select {
	case r := <-done:
		if r.panicValue != nil {
			t.Fatalf("API call panicked: %v", r.panicValue)
		}
		var apiErr *v1.Error
		if !errors.As(r.err, &apiErr) || apiErr == nil {
			t.Fatalf("expected *v1.Error, got %T: %v", r.err, r.err)
		}
		if apiErr.Type != v1.ErrBadResponse {
			t.Fatalf("expected error type %q, got %q", v1.ErrBadResponse, apiErr.Type)
		}
		const decodeMsg = "invalid character '<' looking for beginning of value"
		if apiErr.Msg != decodeMsg {
			t.Fatalf("expected JSON decoding message %q, got %q", decodeMsg, apiErr.Msg)
		}
		if apiErr.Detail == "" {
			t.Fatalf("CASEFILE_BUG: HTTP 200 with invalid JSON returned empty Error.Detail; want raw body %q", responseBody)
		}
		if apiErr.Detail != responseBody {
			t.Fatalf("Error.Detail = %q, want raw body %q", apiErr.Detail, responseBody)
		}
	case <-ctx.Done():
		t.Fatalf("API call did not finish: %v", ctx.Err())
	}
}
