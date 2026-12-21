// Copyright The Prometheus Authors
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

package graphite_test

import (
	"bytes"
	"log"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/graphite"
)

func TestPushEmptyRegistry(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode graphite.HandlerErrorHandling
	}{
		{name: "ContinueOnError", mode: graphite.ContinueOnError},
		{name: "AbortOnError", mode: graphite.AbortOnError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			bridge, err := graphite.NewBridge(&graphite.Config{
				// An address without a port makes any dial attempt fail without using the network.
				URL:           "127.0.0.1",
				Gatherer:      prometheus.NewRegistry(),
				Logger:        log.New(&logs, "", 0),
				ErrorHandling: tc.mode,
			})
			if err != nil {
				t.Fatalf("create bridge: %v", err)
			}
			if err := bridge.Push(); err != nil {
				t.Errorf("push empty registry: %v", err)
			}
			if logs.Len() != 0 {
				t.Errorf("push empty registry logged %q; want no log output", logs.String())
			}
		})
	}
}
