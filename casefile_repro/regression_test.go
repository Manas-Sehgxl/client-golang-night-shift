package casefile_repro

import (
	"bytes"
	"log"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/graphite"
)

func TestGraphiteEmptyMetricRegistryLogsNilAsAn_2203(t *testing.T) {
	for _, mode := range []struct {
		name     string
		handling graphite.HandlerErrorHandling
	}{
		{"AbortOnError", graphite.AbortOnError},
		{"ContinueOnError", graphite.ContinueOnError},
	} {
		t.Run(mode.name, func(t *testing.T) {
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatalf("listen on loopback: %v", err)
			}
			defer listener.Close()

			type result struct {
				setupErr error
				pushErr  error
				log      string
				panicked bool
				panicVal interface{}
			}
			done := make(chan result, 1)
			go func() {
				r := result{panicked: true}
				defer func() {
					r.panicVal = recover()
					done <- r
				}()

				var logged bytes.Buffer
				bridge, err := graphite.NewBridge(&graphite.Config{
					URL:           listener.Addr().String(),
					Timeout:       time.Second,
					Gatherer:      prometheus.NewRegistry(),
					Logger:        log.New(&logged, "", 0),
					ErrorHandling: mode.handling,
				})
				r.setupErr = err
				if err == nil {
					r.pushErr = bridge.Push()
				}
				r.log = logged.String()
				r.panicked = false
			}()

			var got result
			select {
			case got = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Graphite push did not finish within 5 seconds")
			}
			if got.panicked {
				t.Fatalf("Graphite bridge panicked: %v", got.panicVal)
			}
			if got.setupErr != nil {
				t.Fatalf("create Graphite bridge: %v", got.setupErr)
			}

			// A synchronous dial is queued for AcceptTCP even after Push closes its side.
			if err := listener.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
				t.Fatalf("set listener deadline: %v", err)
			}
			conn, err := listener.AcceptTCP()
			dialed := err == nil
			if dialed {
				conn.Close()
			} else if netErr, ok := err.(net.Error); !ok || !netErr.Timeout() {
				t.Fatalf("check for a Graphite connection: %v", err)
			}

			if mode.handling == graphite.ContinueOnError && (dialed || strings.Contains(got.log, "continue on error: <nil>")) {
				t.Fatalf("CASEFILE_BUG: ContinueOnError on an empty registry: Push returned %v, log=%q, connected=%t; want nil, no log, and no connection", got.pushErr, got.log, dialed)
			}
			if got.pushErr != nil || got.log != "" || dialed {
				t.Fatalf("empty registry: Push returned %v, log=%q, connected=%t; want nil, no log, and no connection", got.pushErr, got.log, dialed)
			}
		})
	}
}
