package casefile_repro

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/api"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestApiPrometheusWithTimeoutAndWithLookbackDeltaSendDurationsThe_2199(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	forms := make(chan url.Values, 1)
	client, err := api.NewClient(api.Config{
		Address: "http://prometheus.invalid",
		RoundTripper: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Body != nil {
				defer req.Body.Close()
			}
			r := req.Clone(req.Context())
			if err := r.ParseForm(); err != nil {
				return nil, err
			}
			if r.URL.Path != "/api/v1/query" || r.Form.Get("query") != "2" {
				return nil, fmt.Errorf("unexpected query request: path=%q form=%v", r.URL.Path, r.Form)
			}
			select {
			case forms <- r.Form:
			default:
				return nil, fmt.Errorf("received more than one query request")
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"status":"success","data":{"resultType":"scalar","result":[1,"2"]}}`)),
			}, nil
		}),
	})
	if err != nil {
		t.Fatalf("create API client: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		var queryErr error
		defer func() {
			if p := recover(); p != nil {
				queryErr = fmt.Errorf("query panicked: %v", p)
			}
			done <- queryErr
		}()
		_, _, _, queryErr = v1.NewAPI(client).Query(ctx, "2", time.Time{},
			v1.WithTimeout(1500*time.Millisecond), v1.WithLookbackDelta(time.Microsecond))
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("query failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("query did not complete: %v", ctx.Err())
	}

	var form url.Values
	select {
	case form = <-forms:
	default:
		t.Fatal("no query request captured")
	}

	var rejected []string
	for _, param := range []struct{ name, want, old string }{
		{"timeout", "1.5", "1.5s"},
		{"lookback_delta", "0.000001", "1µs"},
	} {
		values := form[param.name]
		if len(values) != 1 {
			t.Fatalf("expected exactly one %s parameter, got %q", param.name, values)
		}
		switch values[0] {
		case param.want:
		case param.old:
			rejected = append(rejected, fmt.Sprintf("%s=%q, want %q", param.name, values[0], param.want))
		default:
			t.Fatalf("unexpected %s=%q, want %q", param.name, values[0], param.want)
		}
	}
	if len(rejected) != 0 {
		t.Fatalf("CASEFILE_BUG: query sent Go duration strings that Prometheus rejects instead of decimal seconds: %s", strings.Join(rejected, "; "))
	}
}
