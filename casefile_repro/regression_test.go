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

// readFromRecorder exposes the copy fast path without opening a network socket.
type readFromRecorder struct {
	*httptest.ResponseRecorder
}

func (w readFromRecorder) ReadFrom(r io.Reader) (int64, error) {
	// Hide ReadFrom to avoid recursion and commit a status only on a write.
	return io.Copy(struct{ io.Writer }{w.ResponseRecorder}, r)
}

func TestPromhttpReaderFromDelegatorReadFromSetsStatus200BeforeCopying_2155(t *testing.T) {
	type result struct {
		status             int
		count200, count502 float64
		err                error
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
		var copyErr error
		var copied int64
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			copied, copyErr = io.Copy(w, iotest.ErrReader(upstreamErr))
			if copyErr != nil {
				http.Error(w, copyErr.Error(), http.StatusBadGateway)
			}
		})
		serve := func(h http.Handler) int {
			w := readFromRecorder{httptest.NewRecorder()}
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			return w.Code
		}
		control := serve(handler)
		if copied != 0 || copyErr != upstreamErr || control != http.StatusBadGateway {
			got.err = fmt.Errorf("unwrapped control: copied %d bytes, error %v, HTTP %d; want 0 bytes, upstream error, HTTP 502", copied, copyErr, control)
			return
		}

		counter := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "requests_total"}, []string{"code"})
		copied, copyErr = -1, nil
		got.status = serve(promhttp.InstrumentHandlerCounter(counter, handler))
		if copied != 0 || copyErr != upstreamErr {
			got.err = fmt.Errorf("instrumented copy: copied %d bytes, error %v; want 0 bytes and the upstream error", copied, copyErr)
			return
		}
		got.count502 = testutil.ToFloat64(counter.WithLabelValues("502"))
		got.count200 = testutil.ToFloat64(counter.WithLabelValues("200"))
	}()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.count502 != 1 || got.count200 != 0 {
			t.Fatalf("unexpected request counts: code=502: %g, code=200: %g; want 1 and 0", got.count502, got.count200)
		}
		if got.status == http.StatusOK {
			t.Fatal("CASEFILE_BUG: after a zero-byte upstream copy failure, promhttp sent HTTP 200 instead of 502 while recording code=502")
		}
		if got.status != http.StatusBadGateway {
			t.Fatalf("unexpected instrumented response: HTTP %d, want 502", got.status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out running the response copy reproducer")
	}
}
