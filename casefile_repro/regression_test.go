package casefile_repro

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func TestPromhttpAUNITThatIsNotAName_2273(t *testing.T) {
	type scrapeResult struct {
		recorder *httptest.ResponseRecorder
		panicVal any
	}
	done := make(chan scrapeResult, 1)
	go func() {
		var result scrapeResult
		defer func() {
			result.panicVal = recover()
			done <- result
		}()

		reg := prometheus.NewRegistry()
		reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{
			Name: "http_requests_total", Help: "Requests.", Unit: "seconds",
		}))
		reg.MustRegister(prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "queue_length", Help: "Unrelated metric.",
		}))

		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.Header.Set("Accept", "application/openmetrics-text;version=1.0.0")
		recorder := httptest.NewRecorder()
		promhttp.HandlerFor(reg, promhttp.HandlerOpts{EnableOpenMetrics: true}).ServeHTTP(recorder, req)
		result.recorder = recorder
	}()

	var result scrapeResult
	select {
	case result = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out serving the metrics request")
	}
	if result.panicVal != nil {
		t.Fatalf("serving the metrics request panicked: %v", result.panicVal)
	}
	if result.recorder == nil {
		t.Fatal("metrics handler did not return a response")
	}
	if result.recorder.Code != http.StatusOK {
		t.Fatalf("metrics handler returned HTTP %d: %s", result.recorder.Code, result.recorder.Body)
	}
	contentType := result.recorder.Header().Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "application/openmetrics-text" || params["version"] != "1.0.0" {
		t.Fatalf("expected OpenMetrics 1.0.0, got Content-Type %q", contentType)
	}

	body := result.recorder.Body.String()
	if !strings.HasSuffix(body, "\n# EOF\n") {
		t.Fatalf("metrics response is missing the OpenMetrics EOF marker:\n%s", body)
	}
	if !strings.Contains(body, "\nqueue_length ") {
		t.Fatalf("metrics response is missing the unrelated queue_length sample:\n%s", body)
	}

	// The Prometheus parser is not a checkout dependency; check its OpenMetrics 1.0 UNIT suffix rule on the wire.
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 4 && fields[0] == "#" && fields[1] == "UNIT" &&
			!strings.HasSuffix(fields[2], "_"+fields[3]) {
			t.Fatalf("CASEFILE_BUG: OpenMetrics 1.0 parser rejects %q: unit %q is not a suffix of metric %q, invalidating the scrape including queue_length", line, fields[3], fields[2])
		}
	}
}
