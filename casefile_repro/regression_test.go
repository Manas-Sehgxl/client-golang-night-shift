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
		plain, instrumented int
		count502            float64
		err                 error
	}
	done := make(chan result, 1)
	go func() {
		var got result
		defer func() {
			if p := recover(); p != nil {
				got.err = fmt.Errorf("reproducer panicked: %v", p)
			}
			done <- got
		}()

		upstreamErr := errors.New("upstream failed")
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n, err := io.Copy(w, iotest.ErrReader(upstreamErr))
			if n != 0 || err != upstreamErr {
				http.Error(w, fmt.Sprintf("unexpected copy result: (%d, %v)", n, err), http.StatusInternalServerError)
				return
			}
			http.Error(w, err.Error(), http.StatusBadGateway)
		})
		counter := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "requests_total"}, []string{"code"})
		mux := http.NewServeMux()
		mux.Handle("/plain", handler)
		mux.Handle("/instrumented", promhttp.InstrumentHandlerCounter(counter, handler))
		// Use a real HTTP/1 server: its writer implements io.ReaderFrom.
		server := httptest.NewServer(mux)
		defer server.Close()
		client := server.Client()
		client.Timeout = 3 * time.Second

		getStatus := func(path string) (int, error) {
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
				return 0, fmt.Errorf("got HTTP %d with unexpected body %q", resp.StatusCode, body)
			}
			return resp.StatusCode, nil
		}
		if got.plain, got.err = getStatus("/plain"); got.err != nil {
			got.err = fmt.Errorf("plain handler: %w", got.err)
			return
		}
		if got.instrumented, got.err = getStatus("/instrumented"); got.err != nil {
			got.err = fmt.Errorf("instrumented handler: %w", got.err)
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
			t.Fatalf(`requests_total{code="502"} = %g, want 1`, got.count502)
		}
		if got.instrumented == http.StatusOK {
			t.Fatal(`CASEFILE_BUG: instrumented handler sent HTTP 200 after copying zero bytes, while the plain handler sent 502 and requests_total{code="502"} incremented`)
		}
		if got.instrumented != http.StatusBadGateway {
			t.Fatalf("instrumented handler returned HTTP %d, want 502", got.instrumented)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the HTTP reproducer to finish")
	}
}
