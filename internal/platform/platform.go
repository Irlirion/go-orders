package platform

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

func Main(run func(context.Context) error) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}

func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func Database(ctx context.Context) (*sql.DB, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = db.PingContext(startup); err != nil {
		db.Close()
		return nil, errors.New("database connection failed")
	}
	return db, nil
}

// Plaintext is confined to the private Compose network or local loopback.
func Dial(key, local string) (*grpc.ClientConn, error) {
	return grpc.NewClient(Env(key, local), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64<<20)))
}

func Serve(ctx context.Context, local string, register func(*grpc.Server)) error {
	listener, err := net.Listen("tcp", Env("GRPC_ADDR", local))
	if err != nil {
		return err
	}
	server := grpc.NewServer(grpc.UnaryInterceptor(logCall))
	register(server)
	probe := health.NewServer()
	healthpb.RegisterHealthServer(server, probe)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	slog.Info("starting gRPC server", "address", listener.Addr().String())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		probe.Shutdown()
		timeout := time.AfterFunc(10*time.Second, server.Stop)
		defer timeout.Stop()
		server.GracefulStop()
		slog.Info("gRPC server stopped")
		return nil
	}
}

func logCall(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	start := time.Now()
	result, err := next(ctx, req)
	if info.FullMethod != healthpb.Health_Check_FullMethodName {
		slog.Info("rpc", "method", info.FullMethod, "code", status.Code(err).String(), "duration", time.Since(start))
	}
	return result, err
}
