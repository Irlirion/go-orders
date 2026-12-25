package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

func TestPostgres(t *testing.T) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	u, err := url.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "/orders_test", u.Path)
	schema := fmt.Sprintf("orders_test_%d", time.Now().UnixNano())
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	exec := func(query string) {
		t.Helper()
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err)
	}
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	migrate := func(direction string) {
		files := []string{"001_orders", "002_checkout"}
		if direction == "down" {
			files[0], files[1] = files[1], files[0]
		}
		for _, file := range files {
			data, err := os.ReadFile("../../../migrations/" + file + "." + direction + ".sql")
			require.NoError(t, err)
			exec(string(data))
		}
	}
	migrate("up")
	migrate("down")
	migrate("up")
	repo := postgres.New(db)
	s := service.NewOrderService(repo)
	input := order.CreateOrderInput{Items: []order.Item{{Name: "B", Quantity: 2, Price: 150000}, {Name: "A", Quantity: 1, Price: 1}}}
	_, err = s.GetByID(ctx, 1)
	require.ErrorIs(t, err, order.ErrOrderNotFound)

	// Force a failure after writing the order and both items.
	exec("ALTER TABLE order_history ADD CONSTRAINT fail_history CHECK (false)")
	_, err = s.Create(ctx, input)
	require.Error(t, err)
	for _, table := range []string{"orders", "order_items", "order_history"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		require.Zero(t, count)
	}
	exec("ALTER TABLE order_history DROP CONSTRAINT fail_history")
	first, err := s.Create(ctx, input)
	require.NoError(t, err)
	second, err := s.Create(ctx, input)
	require.NoError(t, err)
	all, err := s.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{first, second}, all)

	exec("ALTER TABLE order_history ADD CONSTRAINT fail_processing CHECK (status <> 'processing')")
	_, err = s.UpdateStatus(ctx, first.ID, order.StatusProcessing)
	require.Error(t, err)
	got, err := s.GetByID(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, first, got)
	exec("ALTER TABLE order_history DROP CONSTRAINT fail_processing")

	// Two writers both read new. Only one can append processing.
	updated, err := s.UpdateStatus(ctx, first.ID, order.StatusProcessing)
	require.NoError(t, err)
	_, err = repo.UpdateStatus(ctx, order.StatusNew, updated)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	completed, err := s.UpdateStatus(ctx, first.ID, order.StatusCompleted)
	require.NoError(t, err)
	_, err = s.UpdateStatus(ctx, first.ID, order.StatusCancelled)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	got, err = s.GetByID(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, completed, got)
	require.Len(t, got.History, 3)
	input.CheckoutKey = "a0000000-0000-4000-8000-000000000001"
	checkout, err := s.Create(ctx, input)
	require.NoError(t, err)
	retry, err := s.Create(ctx, input)
	require.NoError(t, err)
	require.Equal(t, checkout.ID, retry.ID)
	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 3)
	stopped, stop := context.WithCancel(ctx)
	stop()
	_, err = s.List(stopped)
	require.ErrorIs(t, err, context.Canceled)
}
