// Copyright (c) 2026 The Jaeger Authors.
// SPDX-License-Identifier: Apache-2.0

package integration

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// TestAdaptiveSampling sends root spans at ten times the target rate and checks that the
// probability served for their operation drops from the initial 0.5. The spans set the
// sampler attributes themselves, because adaptive sampling reads them and SDKs do not emit them.
func TestAdaptiveSampling(t *testing.T) {
	if os.Getenv("SAMPLING") != "adaptive" {
		t.Skip("This test requires environment variable SAMPLING=adaptive")
	}
	s := &E2EStorageIntegration{ConfigFile: "../../config-adaptive-sampling.yaml", SkipStorageCleaner: true}
	s.e2eInitialize(t, "memory")

	var n uint64
	require.Eventually(t, func() bool {
		td := ptrace.NewTraces()
		rs := td.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "adaptive-e2e")
		for range 20 { // 20 spans per second at probability 0.5 is 10 sampled traces per second
			n++
			var traceID pcommon.TraceID
			var spanID pcommon.SpanID
			binary.BigEndian.PutUint64(traceID[8:], n)
			binary.BigEndian.PutUint64(spanID[:], n)
			span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
			span.SetName("op")
			span.SetTraceID(traceID)
			span.SetSpanID(spanID)
			span.Attributes().PutStr("sampler.type", "probabilistic")
			span.Attributes().PutDouble("sampler.param", 0.5)
		}
		if s.TraceWriter.WriteTraces(t.Context(), td) != nil {
			return false
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:5778/api/sampling?service=adaptive-e2e", http.NoBody)
		if err != nil {
			return false
		}
		resp, err := testingHttpClient(t).Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var strategy struct {
			OperationSampling struct {
				PerOperationStrategies []struct {
					ProbabilisticSampling struct{ SamplingRate float64 }
				}
			}
		}
		if json.NewDecoder(resp.Body).Decode(&strategy) != nil {
			return false
		}
		ops := strategy.OperationSampling.PerOperationStrategies
		return len(ops) == 1 && ops[0].ProbabilisticSampling.SamplingRate < 0.25
	}, 60*time.Second, time.Second)
}
