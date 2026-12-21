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
	"testing/iotest"
)

type readFromResponseRecorder struct {
	*httptest.ResponseRecorder
	beforeReadFrom func()
}

func (w readFromResponseRecorder) ReadFrom(r io.Reader) (int64, error) {
	w.beforeReadFrom()
	return io.Copy(w.ResponseRecorder, r)
}

func TestDelegatorReadFrom(t *testing.T) {
	upstreamErr := errors.New("upstream failed")
	largeBody := strings.Repeat("x", 1024)
	for _, tc := range []struct {
		name           string
		body           string
		readErr        error
		explicitStatus int
		wantReadFrom   bool
	}{
		{name: "empty"},
		{name: "error before body", readErr: upstreamErr},
		{name: "error after short body", body: "partial", readErr: upstreamErr},
		{name: "large body", body: largeBody, wantReadFrom: true},
		{name: "error after large body", body: largeBody, readErr: upstreamErr, wantReadFrom: true},
		{name: "header already written", body: "short", explicitStatus: http.StatusCreated, wantReadFrom: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus := http.StatusOK
			if tc.explicitStatus != 0 {
				wantStatus = tc.explicitStatus
			}
			var observed []int
			var usedReadFrom bool
			w := readFromResponseRecorder{httptest.NewRecorder(), func() {
				usedReadFrom = true
				if len(observed) != 1 || observed[0] != wantStatus {
					t.Errorf("observed statuses at start of delegated copy = %v, want [%d]", observed, wantStatus)
				}
			}}
			d := newDelegator(w, func(code int) { observed = append(observed, code) })
			if tc.explicitStatus != 0 {
				d.WriteHeader(tc.explicitStatus)
			}
			var src io.Reader = strings.NewReader(tc.body)
			if tc.readErr != nil {
				src = io.MultiReader(src, iotest.ErrReader(tc.readErr))
			}
			n, err := io.Copy(d, struct{ io.Reader }{src})
			if n != int64(len(tc.body)) || err != tc.readErr {
				t.Errorf("io.Copy = (%d, %v), want (%d, %v)", n, err, len(tc.body), tc.readErr)
			}
			if d.Written() != int64(len(tc.body)) || w.Body.String() != tc.body {
				t.Errorf("wrote %d bytes, recorder body length %d; want %d bytes with the source contents", d.Written(), w.Body.Len(), len(tc.body))
			}
			if usedReadFrom != tc.wantReadFrom {
				t.Errorf("used delegated ReadFrom = %t, want %t", usedReadFrom, tc.wantReadFrom)
			}
			if tc.body == "" {
				if len(observed) != 0 {
					t.Errorf("observed statuses after an empty copy = %v, want none", observed)
				}
				wantStatus = http.StatusBadGateway
				d.WriteHeader(wantStatus)
			}
			if w.Code != wantStatus || d.Status() != wantStatus || len(observed) != 1 || observed[0] != wantStatus {
				t.Errorf("HTTP status = %d, recorded status = %d, observed statuses = %v; want %d for all", w.Code, d.Status(), observed, wantStatus)
			}
		})
	}
}
