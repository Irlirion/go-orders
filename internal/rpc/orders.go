// Package rpc translates between the order domain and its protobuf contract.
package rpc

import (
	"context"
	"errors"
	"log/slog"

	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/service"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type Orders struct {
	pb.UnimplementedOrdersServer
	Service *service.OrderService
}

func encodeItems(items []order.Item) []*pb.Item {
	out := make([]*pb.Item, len(items))
	for i, x := range items {
		out[i] = &pb.Item{Name: x.Name, Price: x.Price, Quantity: int64(x.Quantity)}
	}
	return out
}

func decodeItems(items []*pb.Item) []order.Item {
	out := make([]order.Item, len(items))
	for i, x := range items {
		out[i] = order.Item{Name: x.Name, Price: x.Price, Quantity: int(x.Quantity)}
	}
	return out
}

func encode(o order.Order) *pb.Order {
	return &pb.Order{Id: o.ID, Items: encodeItems(o.Items), Status: string(o.Status), TotalPrice: o.TotalPrice, CreatedAt: timestamppb.New(o.CreatedAt)}
}

func Decode(o *pb.Order) order.Order {
	return order.Order{ID: o.Id, Items: decodeItems(o.Items), Status: order.Status(o.Status), TotalPrice: o.TotalPrice, CreatedAt: o.CreatedAt.AsTime()}
}

func serverError(err error) error {
	switch {
	case errors.Is(err, order.ErrOrderNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, order.ErrInvalidOrder), errors.Is(err, order.ErrInvalidStatus):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, order.ErrInvalidStatusTransition):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	default:
		slog.Error("order operation failed", "error", err)
		return status.Error(codes.Internal, "order operation failed")
	}
}

func (s Orders) Create(ctx context.Context, in *pb.CreateOrder) (*pb.Order, error) {
	o, err := s.Service.Create(ctx, order.CreateOrderInput{Items: decodeItems(in.Items), CheckoutKey: in.CheckoutKey})
	if err != nil {
		return nil, serverError(err)
	}
	return encode(o), nil
}

func (s Orders) Get(ctx context.Context, in *pb.OrderID) (*pb.Order, error) {
	o, err := s.Service.GetByID(ctx, in.Id)
	if err != nil {
		return nil, serverError(err)
	}
	return encode(o), nil
}

func (s Orders) List(ctx context.Context, _ *emptypb.Empty) (*pb.OrderList, error) {
	list, err := s.Service.List(ctx)
	if err != nil {
		return nil, serverError(err)
	}
	result := &pb.OrderList{}
	for _, o := range list {
		result.Orders = append(result.Orders, encode(o))
	}
	return result, nil
}

func (s Orders) UpdateStatus(ctx context.Context, in *pb.ChangeStatus) (*pb.Order, error) {
	o, err := s.Service.UpdateStatus(ctx, in.Id, order.Status(in.Status))
	if err != nil {
		return nil, serverError(err)
	}
	return encode(o), nil
}

func (s Orders) History(ctx context.Context, in *pb.OrderID) (*pb.StatusHistory, error) {
	list, err := s.Service.History(ctx, in.Id)
	if err != nil {
		return nil, serverError(err)
	}
	out := &pb.StatusHistory{}
	for _, h := range list {
		out.Events = append(out.Events, &pb.Event{Status: string(h.Status), ChangedAt: timestamppb.New(h.ChangedAt)})
	}
	return out, nil
}
