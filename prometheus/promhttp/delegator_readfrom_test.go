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

type copyReaderFunc func([]byte) (int, error)

func (f copyReaderFunc) Read(p []byte) (int, error) { return f(p) }

type copyResponseWriter struct {
	*httptest.ResponseRecorder
	readFromCalled bool
}

func (w *copyResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	w.readFromCalled = true
	return io.Copy(w.ResponseRecorder, r)
}

func TestDelegatorReadFrom(t *testing.T) {
	readErr := errors.New("read failed")
	for _, tc := range []struct {
		name          string
		first         string
		firstErr      error
		rest          string
		initialStatus int
		wantDelegate  bool
	}{
		{name: "empty", firstErr: io.EOF},
		{name: "error before any bytes", firstErr: readErr},
		{name: "byte and error in same read", first: "a", firstErr: readErr},
		{name: "successful copy", first: "a", rest: "bc", wantDelegate: true},
		{name: "explicit status", first: "a", rest: "bc", initialStatus: http.StatusCreated, wantDelegate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &copyResponseWriter{ResponseRecorder: httptest.NewRecorder()}
			var observed int
			d := newDelegator(w, func(code int) { observed = code })
			if tc.initialStatus != 0 {
				d.WriteHeader(tc.initialStatus)
			}

			wantStatus := tc.initialStatus
			if wantStatus == 0 && tc.first != "" {
				wantStatus = http.StatusOK
			}
			firstRead := true
			tail := strings.NewReader(tc.rest)
			n, err := io.Copy(d, copyReaderFunc(func(p []byte) (int, error) {
				if firstRead {
					firstRead = false
					if observed != tc.initialStatus {
						t.Errorf("observed status before first read = %d, want %d", observed, tc.initialStatus)
					}
					return copy(p, tc.first), tc.firstErr
				}
				if observed != wantStatus {
					t.Errorf("observed status by second read = %d, want %d", observed, wantStatus)
				}
				return tail.Read(p)
			}))

			wantBody := tc.first + tc.rest
			var wantErr error
			if tc.firstErr != io.EOF {
				wantErr = tc.firstErr
			}
			if n != int64(len(wantBody)) || !errors.Is(err, wantErr) {
				t.Errorf("io.Copy returned (%d, %v), want (%d, %v)", n, err, len(wantBody), wantErr)
			}
			if d.Written() != n || w.Body.String() != wantBody {
				t.Errorf("recorded %d bytes with body %q, want %d bytes with body %q", d.Written(), w.Body.String(), len(wantBody), wantBody)
			}
			if w.readFromCalled != tc.wantDelegate {
				t.Errorf("underlying ReadFrom called = %t, want %t", w.readFromCalled, tc.wantDelegate)
			}
			if d.Status() != wantStatus || observed != wantStatus {
				t.Errorf("recorded status = %d, observed status = %d, want both %d", d.Status(), observed, wantStatus)
			}
			if wantStatus == 0 {
				if err != nil {
					wantStatus = http.StatusBadGateway
					http.Error(d, err.Error(), wantStatus)
				} else {
					wantStatus = http.StatusNoContent
					d.WriteHeader(wantStatus)
				}
			}
			if w.Code != wantStatus || d.Status() != wantStatus || observed != wantStatus {
				t.Errorf("response status = %d, recorded status = %d, observed status = %d, want all %d", w.Code, d.Status(), observed, wantStatus)
			}
		})
	}
}
