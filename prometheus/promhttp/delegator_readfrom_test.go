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

type readerFromRecorder struct {
	*httptest.ResponseRecorder
	readFromCalled bool
}

func (w *readerFromRecorder) ReadFrom(r io.Reader) (int64, error) {
	w.readFromCalled = true
	return io.Copy(w.ResponseRecorder, r)
}

type readFromTestReader func([]byte) (int, error)

func (r readFromTestReader) Read(p []byte) (int, error) { return r(p) }

func TestDelegatorReadFrom(t *testing.T) {
	readErr := errors.New("source failed")
	for _, tc := range []struct {
		name     string
		source   io.Reader
		explicit int
		wantBody string
		wantErr  error
	}{
		{name: "empty", source: strings.NewReader("")},
		{name: "initial error", source: iotest.ErrReader(readErr), wantErr: readErr},
		{name: "success", source: strings.NewReader("payload"), wantBody: "payload"},
		{name: "partial error", source: io.MultiReader(strings.NewReader("payload"), iotest.ErrReader(readErr)), wantBody: "payload", wantErr: readErr},
		{name: "explicit status", source: strings.NewReader("payload"), explicit: http.StatusCreated, wantBody: "payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &readerFromRecorder{ResponseRecorder: httptest.NewRecorder()}
			var observations []int
			d := newDelegator(w, func(code int) { observations = append(observations, code) })
			if tc.explicit != 0 {
				d.WriteHeader(tc.explicit)
			}

			firstRead := true
			source := readFromTestReader(func(p []byte) (int, error) {
				want := tc.explicit
				if !firstRead && tc.wantBody != "" && want == 0 {
					want = http.StatusOK
				}
				if want == 0 && len(observations) != 0 || want != 0 && (len(observations) != 1 || observations[0] != want) {
					t.Errorf("observations before reading source = %v, want status %d (0 means no observation)", observations, want)
				}
				firstRead = false
				return tc.source.Read(p)
			})
			n, err := io.Copy(d, source)
			if n != int64(len(tc.wantBody)) || err != tc.wantErr || d.Written() != n || w.Body.String() != tc.wantBody {
				t.Fatalf("copy = (%d, %v), recorded %d bytes, body %q; want %d bytes, error %v, body %q", n, err, d.Written(), w.Body.String(), len(tc.wantBody), tc.wantErr, tc.wantBody)
			}
			wantStatus := tc.explicit
			if wantStatus == 0 {
				if n == 0 {
					if d.Status() != 0 || len(observations) != 0 {
						t.Fatalf("empty copy set status %d and recorded observations %v", d.Status(), observations)
					}
					wantStatus = http.StatusBadGateway
					http.Error(d, "source unavailable", wantStatus)
				} else {
					wantStatus = http.StatusOK
				}
			}
			if d.Status() != wantStatus || w.Code != wantStatus || len(observations) != 1 || observations[0] != wantStatus {
				t.Errorf("status = %d, response status = %d, observations = %v; want status %d and one observation", d.Status(), w.Code, observations, wantStatus)
			}
			if tc.explicit != 0 && !w.readFromCalled {
				t.Error("copy after explicit status did not use the underlying ReadFrom")
			}
		})
	}
}
