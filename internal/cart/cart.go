package cart

import (
	"context"
	"database/sql"
	"log/slog"

	pb "example.com/order-service/internal/gen/shop/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Server struct {
	pb.UnimplementedCartServer
	DB      *sql.DB
	Catalog pb.CatalogClient
	Orders  pb.OrdersClient
}

func dbError(err error) error {
	slog.Error("cart storage failed", "error", err)
	return status.Error(codes.Internal, "cart storage failed")
}

func (s Server) SetItem(ctx context.Context, in *pb.SetQuantity) (*emptypb.Empty, error) {
	if in.UserId == "" || in.ProductId < 1 || in.Quantity < 0 || in.Quantity > 1000 {
		return nil, status.Error(codes.InvalidArgument, "invalid cart item")
	}
	if in.Quantity > 0 {
		if _, err := s.Catalog.Get(ctx, &pb.ProductID{Id: in.ProductId}); err != nil {
			return nil, err
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, dbError(err)
	}
	defer tx.Rollback()
	// All mutations lock the parent row before touching individual lines.
	_, err = tx.ExecContext(ctx, `INSERT INTO carts(owner_id) VALUES ($1)
 ON CONFLICT(owner_id) DO UPDATE SET revision=gen_random_uuid()`, in.UserId)
	if err != nil {
		return nil, dbError(err)
	}
	if in.Quantity == 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM cart_items WHERE owner_id=$1 AND product_id=$2", in.UserId, in.ProductId)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO cart_items(owner_id,product_id,quantity) VALUES ($1,$2,$3)
 ON CONFLICT(owner_id,product_id) DO UPDATE SET quantity=EXCLUDED.quantity`, in.UserId, in.ProductId, in.Quantity)
	}
	if err != nil {
		return nil, dbError(err)
	}
	if err = tx.Commit(); err != nil {
		return nil, dbError(err)
	}
	return &emptypb.Empty{}, nil
}

func (s Server) Clear(ctx context.Context, in *pb.Owner) (*emptypb.Empty, error) {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM carts WHERE owner_id=$1", in.UserId)
	if err != nil {
		return nil, dbError(err)
	}
	return &emptypb.Empty{}, nil
}

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s Server) basket(ctx context.Context, db reader, owner string) (*pb.Basket, error) {
	products, err := s.Catalog.List(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*pb.Product)
	for _, p := range products.Products {
		byID[p.Id] = p
	}
	rows, err := db.QueryContext(ctx, "SELECT product_id,quantity FROM cart_items WHERE owner_id=$1 ORDER BY product_id", owner)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	b := &pb.Basket{}
	for rows.Next() {
		var id, qty int64
		if err = rows.Scan(&id, &qty); err != nil {
			return nil, dbError(err)
		}
		p := byID[id]
		if p == nil {
			return nil, status.Error(codes.NotFound, "product not found")
		}
		b.Items = append(b.Items, &pb.Line{Product: p, Quantity: qty})
		b.TotalPrice += qty * p.Price
	}
	if err = rows.Err(); err != nil {
		return nil, dbError(err)
	}
	return b, nil
}

func (s Server) Get(ctx context.Context, in *pb.Owner) (*pb.Basket, error) {
	return s.basket(ctx, s.DB, in.UserId)
}

func (s Server) Checkout(ctx context.Context, in *pb.Owner) (*pb.Order, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, dbError(err)
	}
	defer tx.Rollback()
	var revision string
	err = tx.QueryRowContext(ctx, "SELECT revision FROM carts WHERE owner_id=$1 FOR UPDATE", in.UserId).Scan(&revision)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.FailedPrecondition, "empty cart")
	}
	if err != nil {
		return nil, dbError(err)
	}
	b, err := s.basket(ctx, tx, in.UserId)
	if err != nil {
		return nil, err
	}
	if len(b.Items) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "empty cart")
	}
	input := &pb.CreateOrder{CheckoutKey: revision}
	for _, line := range b.Items {
		input.Items = append(input.Items, &pb.Item{Name: line.Product.Name, Price: line.Product.Price, Quantity: line.Quantity})
	}
	// A failed RPC leaves the same revision available for a safe retry.
	result, err := s.Orders.Create(ctx, input)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM carts WHERE owner_id=$1", in.UserId); err != nil {
		return nil, dbError(err)
	}
	if err = tx.Commit(); err != nil {
		return nil, dbError(err)
	}
	return result, nil
}
