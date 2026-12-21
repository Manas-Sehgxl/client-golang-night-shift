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
	"net/url"
	"reflect"
	"testing"
	"time"
)

func TestOptionalDurationURLParams(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []Option
		want url.Values
	}{
		{
			name: "fractional seconds",
			opts: []Option{WithTimeout(1500 * time.Millisecond), WithLookbackDelta(time.Microsecond)},
			want: url.Values{"timeout": {"1.5"}, "lookback_delta": {"0.000001"}},
		},
		{
			name: "whole seconds",
			opts: []Option{WithTimeout(time.Minute), WithLookbackDelta(time.Second)},
			want: url.Values{"timeout": {"60"}, "lookback_delta": {"1"}},
		},
		{
			name: "non-positive durations omitted",
			opts: []Option{WithTimeout(0), WithLookbackDelta(-time.Second)},
			want: url.Values{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := addOptionalURLParams(url.Values{}, tc.opts); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("unexpected URL parameters: want %v, got %v", tc.want, got)
			}
		})
	}
}
