package main

import (
	"context"

	"example.com/order-service/internal/cart"
	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/platform"
	"google.golang.org/grpc"
)

func main() { platform.Main(run) }

func run(ctx context.Context) error {
	db, err := platform.Database(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	catalog, err := platform.Dial("CATALOG_ADDR", "127.0.0.1:50052")
	if err != nil {
		return err
	}
	defer catalog.Close()
	orders, err := platform.Dial("ORDERS_ADDR", "127.0.0.1:50051")
	if err != nil {
		return err
	}
	defer orders.Close()
	return platform.Serve(ctx, "127.0.0.1:50053", func(s *grpc.Server) {
		pb.RegisterCartServer(s, cart.Server{DB: db, Catalog: pb.NewCatalogClient(catalog), Orders: pb.NewOrdersClient(orders)})
	})
}
