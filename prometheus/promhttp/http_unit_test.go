// Copyright 2026 The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package promhttp_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func TestHandlerOpenMetricsUnitSuffix(t *testing.T) {
	for _, tc := range []struct {
		name, version, metric, unit, sample, unitLine string
		counter                                       bool
	}{
		{
			name: "counter suffix matches family name", version: "1.0.0", counter: true,
			metric: "request_duration_seconds_total", unit: "seconds", sample: "request_duration_seconds_total",
			unitLine: "# UNIT request_duration_seconds seconds",
		},
		{
			name: "counter sample suffix is not a family suffix", version: "1.0.0", counter: true,
			metric: "requests_total", unit: "total", sample: "requests_total",
		},
		{
			name: "suffix requires an underscore separator", version: "1.0.0",
			metric: "request_milliseconds", unit: "seconds", sample: "request_milliseconds",
		},
		{
			name: "gauge keeps total in family name", version: "1.0.0",
			metric: "queue_total", unit: "total", sample: "queue_total",
			unitLine: "# UNIT queue_total total",
		},
		{
			name: "escaping changes the suffix on the wire", version: "1.0.0",
			metric: "latency_µs", unit: "µs", sample: "latency__s",
		},
		{
			name: "OpenMetrics 2.0 does not require a suffix", version: "2.0.0-rc", counter: true,
			metric: "requests_total", unit: "seconds", sample: "requests_total",
			unitLine: "# UNIT requests_total seconds",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := prometheus.NewRegistry()
			if tc.counter {
				reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{Name: tc.metric, Help: "Test metric.", Unit: tc.unit}))
			} else {
				reg.MustRegister(prometheus.NewGauge(prometheus.GaugeOpts{Name: tc.metric, Help: "Test metric.", Unit: tc.unit}))
			}
			mfs, err := reg.Gather()
			if err != nil {
				t.Fatal(err)
			}
			// Reuse the same family pointers so an in-place change would be observable.
			gatherer := prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { return mfs, nil })
			req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
			req.Header.Set("Accept", "application/openmetrics-text;version="+tc.version)
			rsp := httptest.NewRecorder()
			promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{EnableOpenMetrics: true}).ServeHTTP(rsp, req)

			if ct := rsp.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/openmetrics-text; version="+tc.version+";") {
				t.Fatalf("unexpected Content-Type: %q", ct)
			}
			body := rsp.Body.String()
			if rsp.Code != http.StatusOK || !strings.Contains(body, "\n"+tc.sample+" ") || !strings.HasSuffix(body, "\n# EOF\n") {
				t.Errorf("expected a complete scrape with sample %q, got status %d:\n%s", tc.sample, rsp.Code, body)
			}
			if tc.unitLine == "" {
				if strings.Contains(body, "\n# UNIT ") {
					t.Errorf("unexpected UNIT metadata:\n%s", body)
				}
			} else if !strings.Contains(body, "\n"+tc.unitLine+"\n") {
				t.Errorf("missing %q:\n%s", tc.unitLine, body)
			}
			if got := mfs[0].GetUnit(); got != tc.unit {
				t.Errorf("handler changed the gathered unit to %q, want %q", got, tc.unit)
			}
		})
	}
}
