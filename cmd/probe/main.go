// Command probe checks the local gRPC server for Docker Compose.
package main

import (
	"context"
	"os"
	"time"

	"example.com/order-service/internal/platform"
	health "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	conn, err := platform.Dial("PROBE_ADDR", "127.0.0.1:50051")
	if err != nil {
		os.Exit(1)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	response, err := health.NewHealthClient(conn).Check(ctx, &health.HealthCheckRequest{})
	if err != nil || response.Status != health.HealthCheckResponse_SERVING {
		os.Exit(1)
	}
}
