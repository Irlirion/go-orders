package catalog

import (
	"context"

	pb "example.com/order-service/internal/gen/shop/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

// The demo assortment is read-only. Cart and orders never write catalog data.
type Server struct{ pb.UnimplementedCatalogServer }

func (Server) List(context.Context, *emptypb.Empty) (*pb.Products, error) {
	return &pb.Products{Products: []*pb.Product{
		{Id: 1, Name: "Keyboard", Price: 150000},
		{Id: 2, Name: "Mouse", Price: 75000},
		{Id: 3, Name: "Monitor", Price: 2300000},
	}}, nil
}

func (s Server) Get(ctx context.Context, id *pb.ProductID) (*pb.Product, error) {
	products, _ := s.List(ctx, &emptypb.Empty{})
	for _, p := range products.Products {
		if p.Id == id.Id {
			return p, nil
		}
	}
	return nil, status.Error(codes.NotFound, "product not found")
}
