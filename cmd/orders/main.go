package main

import (
	"context"

	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/platform"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/rpc"
	"example.com/order-service/internal/service"
	"google.golang.org/grpc"
)

func main() { platform.Main(run) }

func run(ctx context.Context) error {
	db, err := platform.Database(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	orders := service.NewOrderService(postgres.New(db))
	return platform.Serve(ctx, "127.0.0.1:50051", func(s *grpc.Server) {
		pb.RegisterOrdersServer(s, rpc.Orders{Service: orders})
	})
}
