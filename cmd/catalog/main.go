package main

import (
	"context"

	"example.com/order-service/internal/catalog"
	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/platform"
	"google.golang.org/grpc"
)

func main() {
	platform.Main(func(ctx context.Context) error {
		return platform.Serve(ctx, "127.0.0.1:50052", func(s *grpc.Server) { pb.RegisterCatalogServer(s, catalog.Server{}) })
	})
}
