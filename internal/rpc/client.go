package rpc

import (
	"context"

	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Client struct{ Orders pb.OrdersClient }

func clientError(err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return order.ErrOrderNotFound
	case codes.FailedPrecondition:
		return order.ErrInvalidStatusTransition
	default:
		return err
	}
}

func (c Client) Create(ctx context.Context, in order.CreateOrderInput) (order.Order, error) {
	o, err := c.Orders.Create(ctx, &pb.CreateOrder{Items: encodeItems(in.Items)})
	if status.Code(err) == codes.InvalidArgument {
		return order.Order{}, order.ErrInvalidOrder
	}
	if err != nil {
		return order.Order{}, clientError(err)
	}
	return Decode(o), nil
}

func (c Client) GetByID(ctx context.Context, id int64) (order.Order, error) {
	o, err := c.Orders.Get(ctx, &pb.OrderID{Id: id})
	if err != nil {
		return order.Order{}, clientError(err)
	}
	return Decode(o), nil
}

func (c Client) List(ctx context.Context) ([]order.Order, error) {
	result, err := c.Orders.List(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, clientError(err)
	}
	out := make([]order.Order, len(result.Orders))
	for i, o := range result.Orders {
		out[i] = Decode(o)
	}
	return out, nil
}

func (c Client) UpdateStatus(ctx context.Context, id int64, next order.Status) (order.Order, error) {
	o, err := c.Orders.UpdateStatus(ctx, &pb.ChangeStatus{Id: id, Status: string(next)})
	if status.Code(err) == codes.InvalidArgument {
		return order.Order{}, order.ErrInvalidStatus
	}
	if err != nil {
		return order.Order{}, clientError(err)
	}
	return Decode(o), nil
}

func (c Client) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	result, err := c.Orders.History(ctx, &pb.OrderID{Id: id})
	if err != nil {
		return nil, clientError(err)
	}
	out := make([]order.StatusChange, len(result.Events))
	for i, h := range result.Events {
		out[i] = order.StatusChange{Status: order.Status(h.Status), ChangedAt: h.ChangedAt.AsTime()}
	}
	return out, nil
}
