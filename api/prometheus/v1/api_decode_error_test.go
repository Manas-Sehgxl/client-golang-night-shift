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

package v1

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
)

func TestAPIClientDoDecodeErrorDetail(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		into     any
		warnings Warnings
		infos    Infos
	}{
		{
			name: "invalid JSON",
			body: "<html>Bad Gateway</html>\n",
			into: new(json.RawMessage),
		},
		{
			name:     "incompatible data",
			body:     `{"status":"success","data":42,"warnings":["warning"],"infos":["info"]}`,
			into:     new(ConfigResult),
			warnings: Warnings{"warning"},
			infos:    Infos{"info"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tc := &testClient{
				T:   t,
				ch:  make(chan apiClientTest, 1),
				req: &http.Request{},
			}
			tc.ch <- apiClientTest{code: http.StatusOK, response: test.body}
			client := &apiClientImpl{client: tc}
			_, warnings, infos, err := client.Do(context.Background(), tc.req, test.into)

			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *Error, got %T: %v", err, err)
			}
			if apiErr.Type != ErrBadResponse {
				t.Errorf("error type = %q, want %q", apiErr.Type, ErrBadResponse)
			}
			if apiErr.Detail != test.body {
				t.Errorf("error detail = %q, want %q", apiErr.Detail, test.body)
			}
			if !slices.Equal(warnings, test.warnings) || !slices.Equal(infos, test.infos) {
				t.Errorf("warnings and infos = %v, %v; want %v, %v", warnings, infos, test.warnings, test.infos)
			}
		})
	}
}
