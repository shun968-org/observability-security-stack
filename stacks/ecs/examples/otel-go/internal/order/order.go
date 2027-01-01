// Package order は注文の業務のまとまり。サンプルなので、保存先はメモリ上のスライスである。
package order

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

var tracer = otel.Tracer("example.com/orders-api")

// ErrEmptyItem は、注文の item が空のことを表す。
var ErrEmptyItem = errors.New("item が空")

// Order は 1 件の注文。
type Order struct {
	ID        string    `json:"id"`
	Item      string    `json:"item"`
	CreatedAt time.Time `json:"-"`
}

// Service は注文の作成と一覧を持つ。同時に来ても連番が重複しないようロックで守る。
type Service struct {
	ordersCreated metric.Int64Counter

	mu      sync.Mutex
	orders  []Order
	nextSeq int
}

// NewService は、注文の件数を数えるメトリクスと一緒に Service を作る。
func NewService(ordersCreated metric.Int64Counter) *Service {
	return &Service{ordersCreated: ordersCreated}
}

// List は注文の一覧を返す。
func (s *Service) List() []Order {
	s.mu.Lock()
	orders := append([]Order(nil), s.orders...)
	s.mu.Unlock()
	if orders == nil {
		orders = []Order{}
	}
	return orders
}

// Create は注文を作り、作った注文を返す。item が空なら ErrEmptyItem。
func (s *Service) Create(ctx context.Context, item string) (Order, error) {
	if item == "" {
		return Order{}, ErrEmptyItem
	}

	// 連番の id はロックの中で決め、同時に来ても重複しないようにする。
	s.mu.Lock()
	s.nextSeq++
	id := fmt.Sprintf("A-%03d", s.nextSeq)
	s.mu.Unlock()

	if err := saveOrder(ctx, id); err != nil {
		return Order{}, err
	}
	if s.ordersCreated != nil {
		s.ordersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("channel", "web")))
	}

	o := Order{ID: id, Item: item, CreatedAt: time.Now().UTC()}
	s.mu.Lock()
	s.orders = append(s.orders, o)
	s.mu.Unlock()
	return o, nil
}

// saveOrder は、自分で区切りたい処理を子スパンにする例。
func saveOrder(ctx context.Context, orderID string) error {
	ctx, span := tracer.Start(ctx, "saveOrder",
		trace.WithAttributes(attribute.String("order.id", orderID)),
	)
	defer span.End()

	// ログにトレース ID を入れておくと、ログとトレースを ID で突き合わせられる。
	slog.InfoContext(ctx, "注文を保存する",
		"order_id", orderID,
		"trace_id", span.SpanContext().TraceID().String(),
	)

	if err := writeToDB(ctx); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func writeToDB(ctx context.Context) error {
	_ = ctx
	return nil
}
