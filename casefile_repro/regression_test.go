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
	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		var got result
		defer func() {
			if p := recover(); p != nil {
				got.err = fmt.Errorf("unexpected panic: %v", p)
			}
			done <- got
		}()

		upstreamErr := errors.New("upstream failed")
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n, err := io.Copy(w, iotest.ErrReader(upstreamErr))
			if n != 0 || err != upstreamErr {
				http.Error(w, fmt.Sprintf("unexpected copy result: %d bytes, %v", n, err), http.StatusInternalServerError)
				return
			}
			http.Error(w, err.Error(), http.StatusBadGateway)
		})
		request := func(h http.Handler) (int, error) {
			// Use a real HTTP/1 server so io.Copy can use the response writer's ReadFrom.
			server := httptest.NewServer(h)
			defer server.Close()
			client := server.Client()
			client.Timeout = 3 * time.Second
			resp, err := client.Get(server.URL)
			if err != nil {
				return 0, err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return 0, err
			}
			if string(body) != upstreamErr.Error()+"\n" {
				return 0, fmt.Errorf("unexpected response body: %q (HTTP %d)", body, resp.StatusCode)
			}
			return resp.StatusCode, nil
		}

		status, err := request(handler)
		if err != nil {
			got.err = fmt.Errorf("uninstrumented request: %w", err)
			return
		}
		if status != http.StatusBadGateway {
			got.err = fmt.Errorf("uninstrumented status = %d, want 502", status)
			return
		}

		counter := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "requests_total"}, []string{"code"})
		got.status, err = request(promhttp.InstrumentHandlerCounter(counter, handler))
		if err != nil {
			got.err = fmt.Errorf("instrumented request: %w", err)
			return
		}
		if count := testutil.ToFloat64(counter.WithLabelValues("502")); count != 1 {
			got.err = fmt.Errorf(`requests_total{code="502"} = %g, want 1`, count)
		}
	}()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.status == http.StatusOK {
			t.Fatal(`CASEFILE_BUG: promhttp committed HTTP 200 before copying any bytes; the client received 200 instead of 502, although requests_total{code="502"} incremented`)
		}
		if got.status != http.StatusBadGateway {
			t.Fatalf("instrumented status = %d, want 502", got.status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out running the HTTP reproduction")
	}
}
