package casefile_repro

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/api"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestDoGetFallbackFallbackToGETWhenPOSTIsForbidden_1619(t *testing.T) {
	const query = "1 + 2"
	const forbiddenBody = "POST forbidden by proxy"
	var methods []string
	client, err := api.NewClient(api.Config{
		Address: "http://prometheus.invalid",
		RoundTripper: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Body != nil {
				defer req.Body.Close()
			}
			if req.URL.Path != "/api/v1/query" {
				return nil, fmt.Errorf("unexpected query path %q", req.URL.Path)
			}
			if err := req.ParseForm(); err != nil {
				return nil, err
			}
			var status int
			var body string
			switch req.Method {
			case http.MethodPost:
				if req.PostForm.Get("query") != query {
					return nil, fmt.Errorf("unexpected POST form: %v", req.PostForm)
				}
				status, body = http.StatusForbidden, forbiddenBody
			case http.MethodGet:
				if req.URL.Query().Get("query") != query {
					return nil, fmt.Errorf("unexpected GET query: %q", req.URL.RawQuery)
				}
				status, body = http.StatusOK, `{"status":"success","data":{"resultType":"scalar","result":[123,"3"]}}`
			default:
				return nil, fmt.Errorf("unexpected method %q", req.Method)
			}
			methods = append(methods, req.Method)
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	})
	if err != nil {
		t.Fatalf("create API client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type outcome struct {
		value      model.Value
		err        error
		panicValue interface{}
		returned   bool
	}
	done := make(chan outcome, 1)
	go func() {
		var result outcome
		defer func() {
			result.panicValue = recover()
			done <- result
		}()
		result.value, _, result.err = v1.NewAPI(client).Query(ctx, query, time.Time{})
		result.returned = true
	}()

	select {
	case result := <-done:
		if !result.returned {
			t.Fatalf("Query did not return normally (panic: %v)", result.panicValue)
		}
		if len(methods) == 1 && methods[0] == http.MethodPost {
			if apiErr, ok := result.err.(*v1.Error); ok && apiErr.Type == v1.ErrClient && apiErr.Detail == forbiddenBody {
				t.Fatalf("CASEFILE_BUG: Query returned the POST's HTTP 403 Forbidden without retrying with GET: %v", result.err)
			}
		}
		if result.err != nil {
			t.Fatalf("Query failed after requests %v: %v", methods, result.err)
		}
		if len(methods) != 2 || methods[0] != http.MethodPost || methods[1] != http.MethodGet {
			t.Fatalf("request methods = %v, want [POST GET]", methods)
		}
		scalar, ok := result.value.(*model.Scalar)
		if !ok || scalar == nil || scalar.Value != 3 || scalar.Timestamp != model.Time(123000) {
			t.Fatalf("Query result = %#v, want the GET scalar 3 at Unix time 123", result.value)
		}
	case <-ctx.Done():
		t.Fatalf("Query timed out: %v", ctx.Err())
	}
}
