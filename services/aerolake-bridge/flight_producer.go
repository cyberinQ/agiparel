package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

type CheckpointWatermark struct {
	TableName                string `json:"table_name"`
	LastCompactedSequence    uint64 `json:"last_compacted_sequence"`
	LastCompactedTimestampMs int64  `json:"last_compacted_timestamp_ms"`
	TotalCompactedRows       uint64 `json:"total_compacted_rows"`
}

type FlightProducer struct {
	endpoint string
	conn     *grpc.ClientConn
	mu       sync.Mutex
}

func NewFlightProducer(endpoint string) *FlightProducer {
	return &FlightProducer{
		endpoint: endpoint,
	}
}

func resolveFlightCredentials() (credentials.TransportCredentials, error) {
	if caPath := strings.TrimSpace(os.Getenv("AEROLAKE_FLIGHT_TLS_CA_CERT")); caPath != "" {
		return credentials.NewClientTLSFromFile(caPath, strings.TrimSpace(os.Getenv("AEROLAKE_FLIGHT_TLS_SERVER_NAME")))
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("AEROLAKE_ALLOW_INSECURE_FLIGHT")), "true") {
		return insecure.NewCredentials(), nil
	}
	return credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}), nil
}

func (p *FlightProducer) Connect(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.conn != nil {
		return nil
	}

	creds, err := resolveFlightCredentials()
	if err != nil {
		return fmt.Errorf("aerolake flight tls configuration error: %w", err)
	}

	conn, err := grpc.NewClient(p.endpoint, grpc.WithTransportCredentials(creds))
	if err != nil {
		return fmt.Errorf("aerolake flight client init failed for %s: %w", p.endpoint, err)
	}

	dialCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	conn.Connect()
	for {
		state := conn.GetState()
		if state == connectivity.Ready {
			break
		}
		if !conn.WaitForStateChange(dialCtx, state) {
			_ = conn.Close()
			return fmt.Errorf("aerolake flight unreachable at %s: %w", p.endpoint, dialCtx.Err())
		}
	}

	p.conn = conn
	return nil
}

func (p *FlightProducer) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.conn != nil {
		err := p.conn.Close()
		p.conn = nil
		return err
	}
	return nil
}

func (p *FlightProducer) VerifyWatermarkGuard(localPruneBefore time.Time, rawWatermarkJSON []byte) error {
	if len(rawWatermarkJSON) == 0 || string(rawWatermarkJSON) == "{}" {
		return fmt.Errorf("fail-closed: aerolake has not yet committed any durable parquet chunks")
	}

	var wm CheckpointWatermark
	if err := json.Unmarshal(rawWatermarkJSON, &wm); err != nil {
		return fmt.Errorf("malformed watermark metadata: %w", err)
	}

	if wm.LastCompactedTimestampMs <= 0 {
		return fmt.Errorf("invalid watermark timestamp (%d): unverified compaction state", wm.LastCompactedTimestampMs)
	}

	watermarkTime := time.UnixMilli(wm.LastCompactedTimestampMs)
	if localPruneBefore.After(watermarkTime) {
		return fmt.Errorf("safety violation: requested prune horizon %s is ahead of aerolake durable watermark %s",
			localPruneBefore.UTC().Format(time.RFC3339),
			watermarkTime.UTC().Format(time.RFC3339))
	}

	return nil
}

func (p *FlightProducer) CheckSocketLive(timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", p.endpoint, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
