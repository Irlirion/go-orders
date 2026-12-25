package postgres

import (
	"context"
	"database/sql"
	"encoding/json"

	"example.com/order-service/internal/order"
	_ "github.com/lib/pq"
)

type Repository struct{ db *sql.DB }

func New(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, o order.Order) (order.Order, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO orders(total_price,status,created_at,checkout_key)
 VALUES ($1,$2,$3,NULLIF($4,'')::uuid) ON CONFLICT (checkout_key) DO NOTHING RETURNING id`, o.TotalPrice, o.Status, o.CreatedAt, o.CheckoutKey).Scan(&o.ID)
	if err == sql.ErrNoRows {
		// A previous checkout committed but its response may have been lost.
		return scanOrder(tx.QueryRowContext(ctx, selectOrders+" WHERE o.checkout_key=$1", o.CheckoutKey))
	}
	if err != nil {
		return order.Order{}, err
	}
	for i, item := range o.Items {
		_, err = tx.ExecContext(ctx, `INSERT INTO order_items(order_id,position,name,quantity,price)
 VALUES ($1,$2,$3,$4,$5)`, o.ID, i+1, item.Name, item.Quantity, item.Price)
		if err != nil {
			return order.Order{}, err
		}
	}
	return commitChange(ctx, tx, o)
}

func (r *Repository) UpdateStatus(ctx context.Context, expected order.Status, o order.Order) (order.Order, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()
	// PostgreSQL rechecks the predicate after waiting for a competing writer.
	result, err := tx.ExecContext(ctx, `UPDATE orders SET status=$1 WHERE id=$2 AND status=$3`, o.Status, o.ID, expected)
	if err != nil {
		return order.Order{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return order.Order{}, err
	}
	if n == 0 {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	return commitChange(ctx, tx, o)
}

func commitChange(ctx context.Context, tx *sql.Tx, o order.Order) (order.Order, error) {
	if len(o.History) == 0 {
		return order.Order{}, order.ErrInvalidOrder
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO order_history(order_id,status,changed_at)
 VALUES ($1,$2,$3)`, o.ID, o.Status, o.History[len(o.History)-1].ChangedAt)
	if err != nil {
		return order.Order{}, err
	}
	if err = tx.Commit(); err != nil {
		return order.Order{}, err
	}
	return o, nil
}

// Read both collections in one snapshot without multiplying items by history rows.
const selectOrders = `SELECT o.id,o.total_price,o.status,o.created_at,
 (SELECT json_agg(json_build_object('name',name,'quantity',quantity,'price',price) ORDER BY position)
  FROM order_items WHERE order_id=o.id),
 (SELECT json_agg(json_build_object('status',status,'changed_at',changed_at) ORDER BY id)
  FROM order_history WHERE order_id=o.id)
 FROM orders o`

func scanOrder(row interface{ Scan(...any) error }) (order.Order, error) {
	var o order.Order
	var items, history []byte
	err := row.Scan(&o.ID, &o.TotalPrice, &o.Status, &o.CreatedAt, &items, &history)
	if err == sql.ErrNoRows {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, err
	}
	o.CreatedAt = o.CreatedAt.UTC()
	if err = json.Unmarshal(items, &o.Items); err != nil {
		return order.Order{}, err
	}
	if err = json.Unmarshal(history, &o.History); err != nil {
		return order.Order{}, err
	}
	for i := range o.History {
		o.History[i].ChangedAt = o.History[i].ChangedAt.UTC()
	}
	return o, nil
}

func (r *Repository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return scanOrder(r.db.QueryRowContext(ctx, selectOrders+" WHERE o.id=$1", id))
}

func (r *Repository) List(ctx context.Context) ([]order.Order, error) {
	rows, err := r.db.QueryContext(ctx, selectOrders+" ORDER BY o.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []order.Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
