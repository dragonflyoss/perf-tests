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
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

const (
	// spanFetchToken is containerd's HTTP GET bearer token span name.
	spanFetchToken = "remotes.docker.resolver.FetchToken"

	// spanFetchTokenWithOAuth is containerd's HTTP POST OAuth token span name.
	spanFetchTokenWithOAuth = "remotes.docker.resolver.FetchTokenWithOAuth"

	// spanHTTPRequest is containerd's registry HTTP request span name.
	spanHTTPRequest = "remotes.docker.resolver.HTTPRequest"

	// otelStatusCodeError is OpenTelemetry StatusCode STATUS_CODE_ERROR.
	otelStatusCodeError = 2

	// maxOTLPBodyBytes caps a single OTLP trace batch payload.
	maxOTLPBodyBytes = 32 << 20
)

// blobDigestRe extracts the digest segment from a registry /v2/.../blobs/<digest> path.
var blobDigestRe = regexp.MustCompile(`/blobs/(sha256:[0-9a-fA-F]{64})`)

// ContainerdOTelCollector is a lightweight OTLP/HTTP protobuf trace receiver run inside each node agent pod.
type ContainerdOTelCollector interface {
	// Serve listens for containerd OTLP/HTTP traces on addr until ctx is canceled.
	Serve(context.Context, string) error

	// Handler returns the HTTP handler serving /v1/traces, /spans, /reset and /healthz.
	Handler() http.Handler

	// Spans returns a snapshot of all recorded containerd resolver spans.
	Spans() []OTelSpan

	// Reset clears all recorded spans.
	Reset()

	// DecodeProto decodes an OTLP ExportTraceServiceRequest protobuf payload and returns containerd resolver spans.
	DecodeProto([]byte) ([]OTelSpan, error)
}

// containerdOTelCollector implements ContainerdOTelCollector.
type containerdOTelCollector struct {
	// mu guards spans.
	mu sync.Mutex

	// spans buffers decoded containerd resolver spans.
	spans []OTelSpan
}

// NewContainerdOTelCollector creates an in-memory OTLP/HTTP trace receiver for containerd.
func NewContainerdOTelCollector() ContainerdOTelCollector {
	return &containerdOTelCollector{}
}

// Serve listens for containerd OTLP/HTTP traces on addr until ctx is canceled.
func (c *containerdOTelCollector) Serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	srv := &http.Server{
		Handler:           c.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		// Best-effort graceful drain while the node agent pod is shutting down.
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		return err
	}
}

// Handler returns the HTTP handler serving /v1/traces, /spans, /reset and /healthz.
func (c *containerdOTelCollector) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/traces", c.handleTraces)
	mux.HandleFunc("/spans", c.handleSpans)
	mux.HandleFunc("/reset", c.handleReset)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	return mux
}

// Spans returns a snapshot of all recorded containerd resolver spans.
func (c *containerdOTelCollector) Spans() []OTelSpan {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]OTelSpan, len(c.spans))
	copy(out, c.spans)

	return out
}

// Reset clears all recorded spans.
func (c *containerdOTelCollector) Reset() {
	c.mu.Lock()
	c.spans = nil
	c.mu.Unlock()
}

// DecodeProto decodes an OTLP ExportTraceServiceRequest protobuf payload and returns containerd resolver spans.
func (c *containerdOTelCollector) DecodeProto(b []byte) ([]OTelSpan, error) {
	var spans []OTelSpan
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]

		// ExportTraceServiceRequest.resource_spans has field number 1.
		if num == 1 && typ == protowire.BytesType {
			resourceBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			b = b[m:]

			resourceSpans, err := c.decodeResourceSpans(resourceBytes)
			if err != nil {
				return nil, err
			}
			spans = append(spans, resourceSpans...)
			continue
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		b = b[m:]
	}

	return spans, nil
}

// handleTraces decodes incoming OTLP/HTTP protobuf trace batches.
func (c *containerdOTelCollector) handleTraces(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	reader := io.LimitReader(r.Body, maxOTLPBodyBytes)
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(reader)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer func() {
			// Body has already been read; closing the gzip reader releases its buffers.
			_ = gz.Close()
		}()
		reader = io.LimitReader(gz, maxOTLPBodyBytes)
	}

	body, err := io.ReadAll(reader)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	spans, err := c.DecodeProto(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if len(spans) > 0 {
		c.mu.Lock()
		c.spans = append(c.spans, spans...)
		c.mu.Unlock()
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusOK)
}

// handleSpans writes all buffered spans as JSON.
func (c *containerdOTelCollector) handleSpans(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(c.Spans()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// handleReset clears buffered spans.
func (c *containerdOTelCollector) handleReset(w http.ResponseWriter, _ *http.Request) {
	c.Reset()
	w.WriteHeader(http.StatusOK)
}

// decodeResourceSpans decodes ResourceSpans protobuf messages.
func (c *containerdOTelCollector) decodeResourceSpans(b []byte) ([]OTelSpan, error) {
	var spans []OTelSpan
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]

		// ResourceSpans.scope_spans has field number 2.
		if num == 2 && typ == protowire.BytesType {
			scopeBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			b = b[m:]

			scopeSpans, err := c.decodeScopeSpans(scopeBytes)
			if err != nil {
				return nil, err
			}
			spans = append(spans, scopeSpans...)
			continue
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		b = b[m:]
	}

	return spans, nil
}

// decodeScopeSpans decodes ScopeSpans protobuf messages and filters to containerd resolver spans.
func (c *containerdOTelCollector) decodeScopeSpans(b []byte) ([]OTelSpan, error) {
	var spans []OTelSpan
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]

		// ScopeSpans.spans has field number 2.
		if num == 2 && typ == protowire.BytesType {
			spanBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			b = b[m:]

			span, err := c.decodeSpan(spanBytes)
			if err != nil {
				return nil, err
			}
			if span.isResolverSpan() {
				spans = append(spans, span)
			}
			continue
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		b = b[m:]
	}

	return spans, nil
}

// decodeSpan decodes an OpenTelemetry Span protobuf message.
func (c *containerdOTelCollector) decodeSpan(b []byte) (OTelSpan, error) {
	var s OTelSpan
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return OTelSpan{}, protowire.ParseError(n)
		}
		b = b[n:]

		switch {
		case num == 1 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			s.TraceID = hex.EncodeToString(v)
		case num == 2 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			s.SpanID = hex.EncodeToString(v)
		case num == 4 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			s.ParentSpanID = hex.EncodeToString(v)
		case num == 5 && typ == protowire.BytesType:
			v, m := protowire.ConsumeString(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			s.Name = v
		case num == 7 && typ == protowire.Fixed64Type:
			v, m := protowire.ConsumeFixed64(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			s.StartNano = v
		case num == 8 && typ == protowire.Fixed64Type:
			v, m := protowire.ConsumeFixed64(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			s.EndNano = v
		case num == 9 && typ == protowire.BytesType:
			attrBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			if err := s.applyKeyValue(attrBytes); err != nil {
				return OTelSpan{}, err
			}
		case num == 15 && typ == protowire.BytesType:
			statusBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
			isErr, err := c.decodeStatusError(statusBytes)
			if err != nil {
				return OTelSpan{}, err
			}
			s.StatusError = isErr
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return OTelSpan{}, protowire.ParseError(m)
			}
			b = b[m:]
		}
	}

	return s, nil
}

// decodeStatusError decodes an OpenTelemetry Status message and reports whether its code is STATUS_CODE_ERROR.
func (c *containerdOTelCollector) decodeStatusError(b []byte) (bool, error) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return false, protowire.ParseError(n)
		}
		b = b[n:]

		// Status.code has field number 3.
		if num == 3 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return false, protowire.ParseError(m)
			}
			return v == otelStatusCodeError, nil
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return false, protowire.ParseError(m)
		}
		b = b[m:]
	}

	return false, nil
}

// OTelSpan is the subset of an OpenTelemetry span used to classify containerd pulls.
type OTelSpan struct {
	// TraceID is the hex-encoded 16-byte trace id.
	TraceID string `json:"trace_id"`

	// SpanID is the hex-encoded 8-byte span id.
	SpanID string `json:"span_id"`

	// ParentSpanID is the hex-encoded parent span id.
	ParentSpanID string `json:"parent_span_id"`

	// Name is the OTel span name.
	Name string `json:"name"`

	// StartNano is the span start timestamp in Unix nanoseconds.
	StartNano uint64 `json:"start_nano"`

	// EndNano is the span end timestamp in Unix nanoseconds.
	EndNano uint64 `json:"end_nano"`

	// Method is the HTTP request method.
	Method string `json:"method,omitempty"`

	// URL is the full HTTP request URL.
	URL string `json:"url,omitempty"`

	// StatusCode is the HTTP response status code.
	StatusCode int `json:"status_code,omitempty"`

	// StatusError is true when the span status code is STATUS_CODE_ERROR.
	StatusError bool `json:"status_error,omitempty"`
}

// Duration returns the span duration, zero if timestamps are inverted.
func (s *OTelSpan) Duration() time.Duration {
	if s.EndNano <= s.StartNano {
		return 0
	}

	return time.Duration(s.EndNano - s.StartNano)
}

// isResolverSpan reports whether s is a containerd docker resolver span of interest.
func (s *OTelSpan) isResolverSpan() bool {
	return s.Name == spanFetchToken || s.Name == spanFetchTokenWithOAuth || s.Name == spanHTTPRequest
}

// isRedirect reports whether s returned an HTTP 3xx redirect status code.
func (s *OTelSpan) isRedirect() bool {
	switch s.StatusCode {
	case http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

// urlPath extracts the URL path component of s.URL.
func (s *OTelSpan) urlPath() string {
	u, err := url.Parse(s.URL)
	if err != nil {
		return s.URL
	}

	return u.Path
}

// applyKeyValue decodes an OpenTelemetry KeyValue attribute and populates HTTP fields on s.
func (s *OTelSpan) applyKeyValue(b []byte) error {
	var (
		key    string
		strVal string
		intVal int64
		hasInt bool
	)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]

		switch {
		case num == 1 && typ == protowire.BytesType:
			v, m := protowire.ConsumeString(b)
			if m < 0 {
				return protowire.ParseError(m)
			}
			b = b[m:]
			key = v
		case num == 2 && typ == protowire.BytesType:
			valBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return protowire.ParseError(m)
			}
			b = b[m:]
			sv, iv, ok, err := s.decodeAnyValue(valBytes)
			if err != nil {
				return err
			}
			strVal, intVal, hasInt = sv, iv, ok
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return protowire.ParseError(m)
			}
			b = b[m:]
		}
	}

	// Support both legacy (SemConv <= v1.20) and current (SemConv >= v1.21) HTTP attribute keys.
	switch key {
	case "http.request.method", "http.method":
		if s.Method == "" {
			s.Method = strings.ToUpper(strVal)
		}
	case "url.full", "http.url":
		if s.URL == "" {
			s.URL = strVal
		}
	case "http.response.status_code", "http.status_code":
		if s.StatusCode == 0 {
			if hasInt {
				s.StatusCode = int(intVal)
			} else if n, err := strconv.Atoi(strVal); err == nil {
				s.StatusCode = n
			}
		}
	}

	return nil
}

// decodeAnyValue decodes string and integer variants of an OpenTelemetry AnyValue message.
func (s *OTelSpan) decodeAnyValue(b []byte) (string, int64, bool, error) {
	var (
		strVal string
		intVal int64
		hasInt bool
	)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", 0, false, protowire.ParseError(n)
		}
		b = b[n:]

		switch {
		case num == 1 && typ == protowire.BytesType:
			v, m := protowire.ConsumeString(b)
			if m < 0 {
				return "", 0, false, protowire.ParseError(m)
			}
			b = b[m:]
			strVal = v
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return "", 0, false, protowire.ParseError(m)
			}
			b = b[m:]
			intVal = int64(v)
			hasInt = true
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return "", 0, false, protowire.ParseError(m)
			}
			b = b[m:]
		}
	}

	return strVal, intVal, hasInt, nil
}

// ImageDigests holds known config and bootstrap blob digests used to classify blob fetches.
type ImageDigests struct {
	// Configs is the set of lowercase sha256 config digests.
	Configs map[string]struct{}

	// Bootstraps is the optional set of lowercase sha256 bootstrap layer digests.
	Bootstraps map[string]struct{}
}

// PhaseSamples holds request outcomes and durations for one containerd pull phase.
type PhaseSamples struct {
	// Total is the total number of requests observed.
	Total int

	// Succeeded is the number of successful requests.
	Succeeded int

	// Costs are the durations of successful requests.
	Costs []time.Duration
}

// Add appends one completed request sample.
func (p *PhaseSamples) Add(d time.Duration, ok bool) {
	p.Total++
	if ok {
		p.Succeeded++
		p.Costs = append(p.Costs, d)
	}
}

// Merge combines another PhaseSamples into p.
func (p *PhaseSamples) Merge(o *PhaseSamples) {
	p.Total += o.Total
	p.Succeeded += o.Succeeded
	p.Costs = append(p.Costs, o.Costs...)
}

// SortedCosts returns a sorted ascending copy of successful request durations.
func (p *PhaseSamples) SortedCosts() []time.Duration {
	cp := make([]time.Duration, len(p.Costs))
	copy(cp, p.Costs)
	slices.Sort(cp)

	return cp
}

// ContainerdStats aggregates containerd pull phases parsed from upstream OTel spans.
type ContainerdStats struct {
	// Enabled is true when OTel capture was active for at least one node.
	Enabled bool

	// Auth is registry bearer/OAuth token exchange latency and success rate.
	Auth PhaseSamples

	// ManifestResolve is HEAD /v2/.../manifests/... latency and success rate.
	ManifestResolve PhaseSamples

	// ManifestFetch is GET /v2/.../manifests/... latency and success rate.
	ManifestFetch PhaseSamples

	// Config is image config blob download latency and success rate.
	Config PhaseSamples

	// BootstrapHTTP is bootstrap layer HTTP download latency and success rate.
	BootstrapHTTP PhaseSamples
}

// Merge combines another ContainerdStats into c.
func (c *ContainerdStats) Merge(o *ContainerdStats) {
	if o.Enabled {
		c.Enabled = true
	}

	c.Auth.Merge(&o.Auth)
	c.ManifestResolve.Merge(&o.ManifestResolve)
	c.ManifestFetch.Merge(&o.ManifestFetch)
	c.Config.Merge(&o.Config)
	c.BootstrapHTTP.Merge(&o.BootstrapHTTP)
}

// Classify turns raw containerd OTel spans into auth, manifest, config and bootstrap HTTP
// pull stats, chaining 3xx redirects into one logical fetch and excluding normal 401
// auth challenges from failure counts.
func (c *ContainerdStats) Classify(spans []OTelSpan, digests ImageDigests) {
	c.Enabled = true
	if len(spans) == 0 {
		return
	}

	sorted := make([]OTelSpan, len(spans))
	copy(sorted, spans)
	slices.SortFunc(sorted, func(a, b OTelSpan) int {
		if a.StartNano != b.StartNano {
			if a.StartNano < b.StartNano {
				return -1
			}

			return 1
		}

		return strings.Compare(a.SpanID, b.SpanID)
	})

	consumed := make([]bool, len(sorted))
	for i := range sorted {
		if consumed[i] {
			continue
		}

		s := &sorted[i]
		if s.Name == spanFetchToken || s.Name == spanFetchTokenWithOAuth {
			ok := !s.StatusError && s.StatusCode >= 200 && s.StatusCode < 400
			c.Auth.Add(s.Duration(), ok)
			continue
		}

		if s.Name != spanHTTPRequest {
			continue
		}

		path := s.urlPath()
		if strings.Contains(path, "/manifests/") {
			if s.StatusCode == http.StatusUnauthorized {
				continue
			}

			ok := !s.StatusError && s.StatusCode >= 200 && s.StatusCode < 300
			if s.Method == http.MethodHead {
				c.ManifestResolve.Add(s.Duration(), ok)
			} else {
				c.ManifestFetch.Add(s.Duration(), ok)
			}
			continue
		}

		m := blobDigestRe.FindStringSubmatch(path)
		if m == nil || s.StatusCode == http.StatusUnauthorized {
			continue
		}

		digest := strings.ToLower(m[1])
		endNano := s.EndNano
		finalCode := s.StatusCode
		finalErr := s.StatusError

		if s.isRedirect() {
			if nextIdx := c.findRedirectTarget(sorted, consumed, i, digest); nextIdx >= 0 {
				consumed[nextIdx] = true
				target := sorted[nextIdx]
				if target.EndNano > endNano {
					endNano = target.EndNano
				}
				finalCode = target.StatusCode
				finalErr = target.StatusError
			}
		}

		var duration time.Duration
		if endNano > s.StartNano {
			duration = time.Duration(endNano - s.StartNano)
		}
		ok := !finalErr && finalCode >= 200 && finalCode < 300

		if _, isConfig := digests.Configs[digest]; isConfig {
			c.Config.Add(duration, ok)
		} else if _, isBootstrap := digests.Bootstraps[digest]; isBootstrap || len(digests.Bootstraps) == 0 {
			c.BootstrapHTTP.Add(duration, ok)
		}
	}
}

// findRedirectTarget locates the follow-up HTTP span for a 3xx blob redirect within the same trace.
func (c *ContainerdStats) findRedirectTarget(sorted []OTelSpan, consumed []bool, idx int, digest string) int {
	origin := sorted[idx]
	hexDigest := strings.TrimPrefix(digest, "sha256:")
	for j := idx + 1; j < len(sorted); j++ {
		if consumed[j] {
			continue
		}

		candidate := &sorted[j]
		if candidate.Name != spanHTTPRequest || candidate.TraceID != origin.TraceID {
			continue
		}
		if origin.ParentSpanID != "" && candidate.ParentSpanID != origin.ParentSpanID {
			continue
		}
		if blobDigestRe.MatchString(candidate.urlPath()) && !strings.Contains(candidate.URL, hexDigest) {
			continue
		}
		if candidate.StartNano+uint64(time.Millisecond) < origin.StartNano {
			continue
		}

		return j
	}

	return -1
}
