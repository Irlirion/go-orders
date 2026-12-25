package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"example.com/order-service/internal/auth"
	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/platform"
	"example.com/order-service/internal/rpc"
)

// @title Orders API
// @version 2.0
// @description HTTP gateway for orders, catalog and cart.
// @BasePath /
// @securityDefinitions.apikey Bearer
// @in header
// @name Authorization
// @description Enter Bearer followed by a space and the token from /api/v1/auth/login.
func main() { platform.Main(run) }

func run(ctx context.Context) error {
	tokens, err := auth.New(os.Getenv("JWT_SECRET"), os.Getenv("DEMO_USERS"))
	if err != nil {
		return err
	}
	orders, err := platform.Dial("ORDERS_ADDR", "127.0.0.1:50051")
	if err != nil {
		return err
	}
	defer orders.Close()
	catalog, err := platform.Dial("CATALOG_ADDR", "127.0.0.1:50052")
	if err != nil {
		return err
	}
	defer catalog.Close()
	cart, err := platform.Dial("CART_ADDR", "127.0.0.1:50053")
	if err != nil {
		return err
	}
	defer cart.Close()
	address := platform.Env("HTTP_ADDR", ":8080")
	logger := slog.Default()
	router := handler.NewRouter(rpc.Client{Orders: pb.NewOrdersClient(orders)}, logger, &handler.Shop{
		Tokens:  tokens,
		Catalog: pb.NewCatalogClient(catalog),
		Cart:    pb.NewCartClient(cart),
	})
	server := &http.Server{Addr: address, Handler: router, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	logger.Info("starting HTTP server", "address", address)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		logger.Info("shutting down HTTP server")
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		logger.Info("HTTP server stopped")
		return nil
	}
}
