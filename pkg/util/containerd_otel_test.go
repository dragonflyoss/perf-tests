/*
 *     Copyright 2026 The Dragonfly Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package util

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestContainerdStats_Classify(t *testing.T) {
	const (
		cfgDigest   = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		bootDigest  = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
		otherDigest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
		ms          = uint64(time.Millisecond)
	)

	digests := ImageDigests{Configs: map[string]struct{}{cfgDigest: {}}}

	tests := []struct {
		name  string
		spans []OTelSpan
		check func(*testing.T, *ContainerdStats)
	}{
		{
			name: "401 challenge excluded and redirect chained",
			spans: []OTelSpan{
				{TraceID: "t1", SpanID: "s1", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 0, EndNano: 10 * ms, Method: "HEAD", URL: "https://reg.example.com/v2/repo/manifests/v3", StatusCode: 401},
				{TraceID: "t1", SpanID: "s2", ParentSpanID: "p1", Name: spanFetchToken, StartNano: 10 * ms, EndNano: 50 * ms, Method: "GET", URL: "https://auth.example.com/token", StatusCode: 200},
				{TraceID: "t1", SpanID: "s3", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 50 * ms, EndNano: 65 * ms, Method: "HEAD", URL: "https://reg.example.com/v2/repo/manifests/v3", StatusCode: 200},
				{TraceID: "t1", SpanID: "s4", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 65 * ms, EndNano: 90 * ms, Method: "GET", URL: "https://reg.example.com/v2/repo/manifests/sha256:aaa", StatusCode: 200},
				{TraceID: "t1", SpanID: "s5", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 90 * ms, EndNano: 110 * ms, Method: "GET", URL: "https://reg.example.com/v2/repo/blobs/" + cfgDigest, StatusCode: 200},
				{TraceID: "t1", SpanID: "s6", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 110 * ms, EndNano: 118 * ms, Method: "GET", URL: "https://reg.example.com/v2/repo/blobs/" + bootDigest, StatusCode: 307},
				{TraceID: "t1", SpanID: "s7", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 118 * ms, EndNano: 210 * ms, Method: "GET", URL: "https://oss.example.com/bucket/2222222222222222222222222222222222222222222222222222222222222222?sig=xyz", StatusCode: 200},
			},
			check: func(t *testing.T, got *ContainerdStats) {
				if got.Auth.Total != 1 || got.Auth.Succeeded != 1 || got.Auth.Costs[0] != 40*time.Millisecond {
					t.Errorf("Auth = %+v, want 1 ok 40ms", got.Auth)
				}
				if got.ManifestResolve.Total != 1 || got.ManifestResolve.Costs[0] != 15*time.Millisecond {
					t.Errorf("ManifestResolve = %+v, want 1 ok 15ms", got.ManifestResolve)
				}
				if got.ManifestFetch.Total != 1 || got.ManifestFetch.Costs[0] != 25*time.Millisecond {
					t.Errorf("ManifestFetch = %+v, want 1 ok 25ms", got.ManifestFetch)
				}
				if got.Config.Total != 1 || got.Config.Costs[0] != 20*time.Millisecond {
					t.Errorf("Config = %+v, want 1 ok 20ms", got.Config)
				}
				if got.BootstrapHTTP.Total != 1 || got.BootstrapHTTP.Succeeded != 1 || got.BootstrapHTTP.Costs[0] != 100*time.Millisecond {
					t.Errorf("BootstrapHTTP = %+v, want 1 ok 100ms", got.BootstrapHTTP)
				}
			},
		},
		{
			name: "auth and manifest errors counted as failed",
			spans: []OTelSpan{
				{TraceID: "t2", SpanID: "s1", Name: spanFetchTokenWithOAuth, StartNano: 0, EndNano: 30 * ms, StatusCode: 403},
				{TraceID: "t2", SpanID: "s2", Name: spanHTTPRequest, StartNano: 30 * ms, EndNano: 80 * ms, Method: "GET", URL: "https://reg.example.com/v2/repo/manifests/v3", StatusCode: 500, StatusError: true},
			},
			check: func(t *testing.T, got *ContainerdStats) {
				if got.Auth.Total != 1 || got.Auth.Succeeded != 0 {
					t.Errorf("Auth = %+v, want 1 total 0 ok", got.Auth)
				}
				if got.ManifestFetch.Total != 1 || got.ManifestFetch.Succeeded != 0 {
					t.Errorf("ManifestFetch = %+v, want 1 total 0 ok", got.ManifestFetch)
				}
			},
		},
		{
			name: "redirect does not chain across different traces or blob digests",
			spans: []OTelSpan{
				{TraceID: "t1", SpanID: "s1", ParentSpanID: "p1", Name: spanHTTPRequest, StartNano: 0, EndNano: 10 * ms, Method: "GET", URL: "https://reg.example.com/v2/repo/blobs/" + bootDigest, StatusCode: 307},
				{TraceID: "t2", SpanID: "s2", ParentSpanID: "p2", Name: spanHTTPRequest, StartNano: 10 * ms, EndNano: 50 * ms, Method: "GET", URL: "https://reg.example.com/v2/repo/blobs/" + otherDigest, StatusCode: 200},
			},
			check: func(t *testing.T, got *ContainerdStats) {
				if got.BootstrapHTTP.Total != 2 || got.BootstrapHTTP.Succeeded != 1 || got.BootstrapHTTP.Costs[0] != 40*time.Millisecond {
					t.Errorf("BootstrapHTTP = %+v, want 2 total 1 ok 40ms", got.BootstrapHTTP)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got ContainerdStats
			got.Classify(tc.spans, digests)
			tc.check(t, &got)
		})
	}
}

func TestContainerdStats_Merge(t *testing.T) {
	var merged ContainerdStats
	node1 := ContainerdStats{
		Enabled: true,
		Auth:    PhaseSamples{Total: 2, Succeeded: 2, Costs: []time.Duration{50 * time.Millisecond, 20 * time.Millisecond}},
		Config:  PhaseSamples{Total: 1, Succeeded: 0},
	}
	node2 := ContainerdStats{
		Enabled: true,
		Auth:    PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{30 * time.Millisecond}},
		Config:  PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{15 * time.Millisecond}},
	}

	merged.Merge(&node1)
	merged.Merge(&node2)

	if !merged.Enabled || merged.Auth.Total != 3 || merged.Auth.Succeeded != 3 || merged.Config.Total != 2 || merged.Config.Succeeded != 1 {
		t.Fatalf("merged = %+v", merged)
	}
	wantCosts := []time.Duration{20 * time.Millisecond, 30 * time.Millisecond, 50 * time.Millisecond}
	if got := merged.Auth.SortedCosts(); !slices.Equal(got, wantCosts) {
		t.Errorf("Auth.SortedCosts() = %v, want %v", got, wantCosts)
	}
}

func TestContainerdOTelCollector_Handler(t *testing.T) {
	var avURL, kvURL, avCode, kvCode, avMethod, kvMethod, statusErr, spanGzip, spanLegacy, ignored, ss, rs, reqGzip, ss2, rs2, reqLegacy []byte
	avURL = protowire.AppendString(protowire.AppendTag(avURL, 1, protowire.BytesType), "https://auth.example.com/token")
	kvURL = protowire.AppendBytes(protowire.AppendTag(protowire.AppendString(protowire.AppendTag(kvURL, 1, protowire.BytesType), "url.full"), 2, protowire.BytesType), avURL)
	avCode = protowire.AppendVarint(protowire.AppendTag(avCode, 3, protowire.VarintType), 200)
	kvCode = protowire.AppendBytes(protowire.AppendTag(protowire.AppendString(protowire.AppendTag(kvCode, 1, protowire.BytesType), "http.response.status_code"), 2, protowire.BytesType), avCode)
	spanGzip = protowire.AppendBytes(protowire.AppendTag(spanGzip, 1, protowire.BytesType), []byte{1, 2})
	spanGzip = protowire.AppendString(protowire.AppendTag(spanGzip, 5, protowire.BytesType), spanFetchToken)
	spanGzip = protowire.AppendFixed64(protowire.AppendTag(spanGzip, 7, protowire.Fixed64Type), uint64(10*time.Millisecond))
	spanGzip = protowire.AppendFixed64(protowire.AppendTag(spanGzip, 8, protowire.Fixed64Type), uint64(50*time.Millisecond))
	spanGzip = protowire.AppendBytes(protowire.AppendTag(spanGzip, 9, protowire.BytesType), kvURL)
	spanGzip = protowire.AppendBytes(protowire.AppendTag(spanGzip, 9, protowire.BytesType), kvCode)
	ignored = protowire.AppendString(protowire.AppendTag(ignored, 5, protowire.BytesType), "containerd.other.Span")
	ss = protowire.AppendBytes(protowire.AppendTag(ss, 2, protowire.BytesType), spanGzip)
	ss = protowire.AppendBytes(protowire.AppendTag(ss, 2, protowire.BytesType), ignored)
	rs = protowire.AppendBytes(protowire.AppendTag(rs, 2, protowire.BytesType), ss)
	reqGzip = protowire.AppendBytes(protowire.AppendTag(reqGzip, 1, protowire.BytesType), rs)

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(reqGzip); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	var avLegacyURL, kvLegacyURL, avLegacyCode, kvLegacyCode []byte
	avMethod = protowire.AppendString(protowire.AppendTag(avMethod, 1, protowire.BytesType), "head")
	kvMethod = protowire.AppendBytes(protowire.AppendTag(protowire.AppendString(protowire.AppendTag(kvMethod, 1, protowire.BytesType), "http.method"), 2, protowire.BytesType), avMethod)
	avLegacyURL = protowire.AppendString(protowire.AppendTag(avLegacyURL, 1, protowire.BytesType), "https://reg.example.com/v2/repo/manifests/v3")
	kvLegacyURL = protowire.AppendBytes(protowire.AppendTag(protowire.AppendString(protowire.AppendTag(kvLegacyURL, 1, protowire.BytesType), "http.url"), 2, protowire.BytesType), avLegacyURL)
	avLegacyCode = protowire.AppendString(protowire.AppendTag(avLegacyCode, 1, protowire.BytesType), "503")
	kvLegacyCode = protowire.AppendBytes(protowire.AppendTag(protowire.AppendString(protowire.AppendTag(kvLegacyCode, 1, protowire.BytesType), "http.status_code"), 2, protowire.BytesType), avLegacyCode)
	statusErr = protowire.AppendVarint(protowire.AppendTag(statusErr, 3, protowire.VarintType), otelStatusCodeError)
	spanLegacy = protowire.AppendString(protowire.AppendTag(spanLegacy, 5, protowire.BytesType), spanHTTPRequest)
	spanLegacy = protowire.AppendFixed64(protowire.AppendTag(spanLegacy, 7, protowire.Fixed64Type), uint64(5*time.Millisecond))
	spanLegacy = protowire.AppendFixed64(protowire.AppendTag(spanLegacy, 8, protowire.Fixed64Type), uint64(25*time.Millisecond))
	spanLegacy = protowire.AppendBytes(protowire.AppendTag(spanLegacy, 9, protowire.BytesType), kvMethod)
	spanLegacy = protowire.AppendBytes(protowire.AppendTag(spanLegacy, 9, protowire.BytesType), kvLegacyURL)
	spanLegacy = protowire.AppendBytes(protowire.AppendTag(spanLegacy, 9, protowire.BytesType), kvLegacyCode)
	spanLegacy = protowire.AppendBytes(protowire.AppendTag(spanLegacy, 15, protowire.BytesType), statusErr)
	ss2 = protowire.AppendBytes(protowire.AppendTag(ss2, 2, protowire.BytesType), spanLegacy)
	rs2 = protowire.AppendBytes(protowire.AppendTag(rs2, 2, protowire.BytesType), ss2)
	reqLegacy = protowire.AppendBytes(protowire.AppendTag(reqLegacy, 1, protowire.BytesType), rs2)

	collector := NewContainerdOTelCollector()
	handler := collector.Handler()

	tests := []struct {
		name       string
		method     string
		path       string
		encoding   string
		body       []byte
		wantStatus int
		check      func(*testing.T, *httptest.ResponseRecorder)
	}{
		{
			name:       "healthz returns 200",
			method:     http.MethodGet,
			path:       "/healthz",
			wantStatus: http.StatusOK,
		},
		{
			name:       "traces rejects GET with 405",
			method:     http.MethodGet,
			path:       "/v1/traces",
			wantStatus: http.StatusMethodNotAllowed,
		},
		{
			name:       "traces rejects malformed protobuf with 400",
			method:     http.MethodPost,
			path:       "/v1/traces",
			body:       []byte{0xff, 0xff, 0xff},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "traces accepts gzip protobuf and filters resolver spans",
			method:     http.MethodPost,
			path:       "/v1/traces",
			encoding:   "gzip",
			body:       gzBuf.Bytes(),
			wantStatus: http.StatusOK,
		},
		{
			name:       "traces decodes legacy semconv attributes and error status",
			method:     http.MethodPost,
			path:       "/v1/traces",
			body:       reqLegacy,
			wantStatus: http.StatusOK,
		},
		{
			name:       "spans returns both decoded spans as json",
			method:     http.MethodGet,
			path:       "/spans",
			wantStatus: http.StatusOK,
			check: func(t *testing.T, rec *httptest.ResponseRecorder) {
				var spans []OTelSpan
				if err := json.Unmarshal(rec.Body.Bytes(), &spans); err != nil {
					t.Fatalf("unmarshal /spans: %v", err)
				}
				if len(spans) != 2 {
					t.Fatalf("len(spans) = %d, want 2", len(spans))
				}
				if spans[0].Name != spanFetchToken || spans[0].StatusCode != 200 || spans[0].Duration() != 40*time.Millisecond {
					t.Errorf("spans[0] = %+v", spans[0])
				}
				if spans[1].Method != "HEAD" || spans[1].StatusCode != 503 || !spans[1].StatusError || spans[1].Duration() != 20*time.Millisecond {
					t.Errorf("spans[1] = %+v", spans[1])
				}
			},
		},
		{
			name:       "reset clears buffered spans",
			method:     http.MethodPost,
			path:       "/reset",
			wantStatus: http.StatusOK,
			check: func(t *testing.T, _ *httptest.ResponseRecorder) {
				if got := collector.Spans(); len(got) != 0 {
					t.Errorf("len(Spans) after reset = %d, want 0", len(got))
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(tc.body))
			if tc.encoding != "" {
				req.Header.Set("Content-Encoding", tc.encoding)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("%s %s status = %d, want %d", tc.method, tc.path, rec.Code, tc.wantStatus)
			}
			if tc.check != nil {
				tc.check(t, rec)
			}
		})
	}
}
