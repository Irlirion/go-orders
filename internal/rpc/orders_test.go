package rpc_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/rpc"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// Exercise both adapters and real protobuf serialization without opening a TCP port.
func ordersClient(t *testing.T, repo order.Repository) (context.Context, rpc.Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterOrdersServer(server, rpc.Orders{Service: service.NewOrderService(repo)})
	t.Cleanup(server.Stop)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve orders: %v", err)
		}
	}()
	conn, err := grpc.NewClient("passthrough:///orders",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return ctx, rpc.Client{Orders: pb.NewOrdersClient(conn)}
}

func TestOrdersRoundTrip(t *testing.T) {
	ctx, client := ordersClient(t, memory.NewOrderRepository())
	list, err := client.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{}, list)

	items := []order.Item{
		{Name: "Клавиатура", Quantity: 2, Price: 150000},
		{Name: "Mouse", Quantity: 1, Price: 75000},
	}
	created, err := client.Create(ctx, order.CreateOrderInput{Items: items})
	require.NoError(t, err)
	require.Positive(t, created.ID)
	require.Equal(t, items, created.Items)
	require.Equal(t, int64(375000), created.TotalPrice)
	require.Equal(t, order.StatusNew, created.Status)
	require.False(t, created.CreatedAt.IsZero())

	want := created
	for _, next := range []order.Status{order.StatusProcessing, order.StatusCompleted} {
		got, err := client.UpdateStatus(ctx, created.ID, next)
		require.NoError(t, err)
		want.Status = next
		require.Equal(t, want, got)
	}
	_, err = client.UpdateStatus(ctx, created.ID, order.StatusCancelled)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	got, err := client.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, want, got)
	list, err = client.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{want}, list)

	history, err := client.History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Equal(t, created.CreatedAt, history[0].ChangedAt)
	for i, expected := range []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted} {
		require.Equal(t, expected, history[i].Status)
		if i > 0 {
			require.False(t, history[i].ChangedAt.Before(history[i-1].ChangedAt))
		}
	}
}

func TestOrdersDomainErrors(t *testing.T) {
	ctx, client := ordersClient(t, memory.NewOrderRepository())
	_, err := client.Create(ctx, order.CreateOrderInput{})
	require.ErrorIs(t, err, order.ErrInvalidOrder)
	_, err = client.UpdateStatus(ctx, 42, "unknown")
	require.ErrorIs(t, err, order.ErrInvalidStatus)
	_, err = client.UpdateStatus(ctx, 42, order.StatusProcessing)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = client.GetByID(ctx, 42)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = client.History(ctx, 42)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

type failingRepository struct {
	*memory.OrderRepository
	err error
}

func (r failingRepository) List(context.Context) ([]order.Order, error) {
	return nil, r.err
}

func TestOrdersRepositoryErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{
		{context.Canceled, codes.Canceled},
		{context.DeadlineExceeded, codes.DeadlineExceeded},
		{errors.New("private database details"), codes.Internal},
	} {
		t.Run(tc.code.String(), func(t *testing.T) {
			ctx, client := ordersClient(t, failingRepository{memory.NewOrderRepository(), tc.err})
			_, err := client.List(ctx)
			require.Equal(t, tc.code, status.Code(err))
			require.NotContains(t, err.Error(), "private database details")
		})
	}
}

func TestCanceledCreateDoesNotSaveOrder(t *testing.T) {
	ctx, client := ordersClient(t, memory.NewOrderRepository())
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := client.Create(canceled, order.CreateOrderInput{
		Items: []order.Item{{Name: "Keyboard", Quantity: 1, Price: 150000}},
	})
	require.Equal(t, codes.Canceled, status.Code(err))
	list, err := client.List(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
}
