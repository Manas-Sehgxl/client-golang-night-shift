package casefile_repro

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestPromhttpReaderFromDelegatorReadFromSetsStatus200BeforeCopying_2155(t *testing.T) {
	type observation struct {
		plain, instrumented int
		count502            float64
		err                 error
	}
	done := make(chan observation, 1)
	go func() {
		var got observation
		defer func() {
			if p := recover(); p != nil {
				got.err = fmt.Errorf("unexpected panic: %v", p)
			}
			done <- got
		}()

		upstreamErr := errors.New("upstream failed")
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n, err := io.Copy(w, iotest.ErrReader(upstreamErr))
			if n != 0 || !errors.Is(err, upstreamErr) {
				http.Error(w, fmt.Sprintf("unexpected copy result: %d bytes, %v", n, err), http.StatusInternalServerError)
				return
			}
			http.Error(w, upstreamErr.Error(), http.StatusBadGateway)
		})
		counter := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "requests_total"}, []string{"code"})
		mux := http.NewServeMux()
		mux.Handle("/plain", handler)
		mux.Handle("/instrumented", promhttp.InstrumentHandlerCounter(counter, handler))
		server := httptest.NewServer(mux)
		defer server.Close()
		client := server.Client()
		client.Timeout = 3 * time.Second

		request := func(path string) (int, error) {
			resp, err := client.Get(server.URL + path)
			if err != nil {
				return 0, err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return 0, err
			}
			if string(body) != upstreamErr.Error()+"\n" {
				return 0, fmt.Errorf("unexpected response body: %q", body)
			}
			return resp.StatusCode, nil
		}

		var err error
		if got.plain, err = request("/plain"); err != nil {
			got.err = fmt.Errorf("plain request: %w", err)
			return
		}
		if got.instrumented, err = request("/instrumented"); err != nil {
			got.err = fmt.Errorf("instrumented request: %w", err)
			return
		}
		got.count502 = testutil.ToFloat64(counter.WithLabelValues("502"))
	}()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.plain != http.StatusBadGateway {
			t.Fatalf("plain handler returned HTTP %d, want 502", got.plain)
		}
		if got.count502 != 1 {
			t.Fatalf(`requests_total{code="502"} = %v, want 1`, got.count502)
		}
		if got.instrumented == http.StatusOK {
			t.Fatal(`CASEFILE_BUG: a zero-byte copy failure returned HTTP 200 with promhttp instead of HTTP 502, although requests_total{code="502"} incremented`)
		}
		if got.instrumented != http.StatusBadGateway {
			t.Fatalf("instrumented handler returned HTTP %d, want 502", got.instrumented)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out running the HTTP reproducer")
	}
}
