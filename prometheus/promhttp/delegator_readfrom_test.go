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

package promhttp

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type readFromRecorder struct {
	*httptest.ResponseRecorder
	readFrom func(io.Reader) (int64, error)
}

func (r readFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	return r.readFrom(src)
}

type readFromTestReader func([]byte) (int, error)

func (r readFromTestReader) Read(p []byte) (int, error) { return r(p) }

func TestDelegatorReadFrom(t *testing.T) {
	readErr := errors.New("source failed")
	tests := []struct {
		name       string
		first      string
		firstErr   error
		rest       string
		header     int
		wantErr    error
		wantStatus int
		wantFast   bool
	}{
		{name: "empty", firstErr: io.EOF},
		{name: "immediate error", firstErr: readErr, wantErr: readErr},
		{name: "data with EOF", first: "abc", firstErr: io.EOF, wantStatus: http.StatusOK},
		{name: "data with error", first: "abc", firstErr: readErr, wantErr: readErr, wantStatus: http.StatusOK},
		{name: "delegates remaining bytes", first: "abc", rest: "def", wantStatus: http.StatusOK, wantFast: true},
		{name: "header already written", first: "abc", rest: "def", header: http.StatusAccepted, wantStatus: http.StatusAccepted, wantFast: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			var observed []int
			var delegated bool
			d := newDelegator(readFromRecorder{rec, func(src io.Reader) (int64, error) {
				delegated = true
				if len(observed) != 1 || observed[0] != tt.wantStatus {
					t.Errorf("observed statuses before delegating = %v, want [%d]", observed, tt.wantStatus)
				}
				return io.Copy(rec, src)
			}}, func(status int) {
				observed = append(observed, status)
			})
			if tt.header != 0 {
				d.WriteHeader(tt.header)
			}
			reads := 0
			rest := strings.NewReader(tt.rest)
			src := readFromTestReader(func(p []byte) (int, error) {
				reads++
				switch reads {
				case 1, 2:
					if d.Status() != tt.header {
						t.Errorf("status before source supplies bytes = %d, want %d", d.Status(), tt.header)
					}
					if reads == 1 {
						return 0, nil
					}
					return copy(p, tt.first), tt.firstErr
				default:
					return rest.Read(p)
				}
			})

			n, err := io.Copy(d, src)
			wantBody := tt.first + tt.rest
			if n != int64(len(wantBody)) || err != tt.wantErr || d.Written() != n {
				t.Errorf("copy = (%d, %v), recorded %d bytes; want (%d, %v)", n, err, d.Written(), len(wantBody), tt.wantErr)
			}
			if rec.Body.String() != wantBody || d.Status() != tt.wantStatus || delegated != tt.wantFast {
				t.Errorf("body = %q, status = %d, delegated = %t; want %q, %d, %t", rec.Body.String(), d.Status(), delegated, wantBody, tt.wantStatus, tt.wantFast)
			}
			if tt.wantStatus == 0 {
				if len(observed) != 0 {
					t.Errorf("observed statuses after zero-byte copy = %v, want none", observed)
				}
				d.WriteHeader(http.StatusBadGateway)
				if rec.Code != http.StatusBadGateway || len(observed) != 1 || observed[0] != http.StatusBadGateway {
					t.Errorf("status after explicit header = %d, observed %v; want 502, [502]", rec.Code, observed)
				}
			} else if len(observed) != 1 || observed[0] != tt.wantStatus {
				t.Errorf("observed statuses = %v, want [%d]", observed, tt.wantStatus)
			}
		})
	}
}
