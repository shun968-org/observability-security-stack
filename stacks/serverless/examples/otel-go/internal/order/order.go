// Package order は注文の業務のまとまり。保存先は Store インターフェースで差し替える
// (本番は Aurora DSQL、ローカルとテストはメモリ)。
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

// Store は注文の保存先。テストではメモリ実装、本番では Aurora DSQL 実装を使う。
type Store interface {
	// List は注文を古い順に返す。
	List(ctx context.Context) ([]Order, error)
	// Create は注文を保存し、作った注文を返す。
	Create(ctx context.Context, item string) (Order, error)
}

// Service は注文の作成と一覧を持つ。ルールと計測はここに置き、保存は Store に任せる。
type Service struct {
	store         Store
	ordersCreated metric.Int64Counter
}

// NewService は、保存先と注文の件数を数えるメトリクスと一緒に Service を作る。
func NewService(store Store, ordersCreated metric.Int64Counter) *Service {
	return &Service{store: store, ordersCreated: ordersCreated}
}

// List は注文の一覧を返す。
func (s *Service) List(ctx context.Context) ([]Order, error) {
	orders, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if orders == nil {
		orders = []Order{}
	}
	return orders, nil
}

// Create は注文を作り、作った注文を返す。item が空なら ErrEmptyItem。
func (s *Service) Create(ctx context.Context, item string) (Order, error) {
	if item == "" {
		return Order{}, ErrEmptyItem
	}
	ctx, span := tracer.Start(ctx, "saveOrder")
	defer span.End()

	o, err := s.store.Create(ctx, item)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return Order{}, err
	}
	span.SetAttributes(attribute.String("order.id", o.ID))

	// ログにトレース ID を入れておくと、ログとトレースを ID で突き合わせられる。
	// 注文の中身や DB の結果はログに出さない。
	// リクエストごとの info ログは出さない(ログの量を抑える。ADR-0008)。
	slog.DebugContext(ctx, "注文を保存した",
		"order_id", o.ID,
		"trace_id", span.SpanContext().TraceID().String(),
	)
	if s.ordersCreated != nil {
		s.ordersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("channel", "web")))
	}
	return o, nil
}

// MemoryStore は注文の保存先のメモリ実装。ローカル開発とテストで使う。
type MemoryStore struct {
	mu      sync.Mutex
	orders  []Order
	nextSeq int
}

// NewMemoryStore は空のメモリ実装を作る。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

// List は注文の一覧を返す。
func (s *MemoryStore) List(context.Context) ([]Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Order(nil), s.orders...), nil
}

// Create は連番の id で注文を作る。
func (s *MemoryStore) Create(_ context.Context, item string) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSeq++
	o := Order{ID: fmt.Sprintf("A-%03d", s.nextSeq), Item: item, CreatedAt: time.Now().UTC()}
	s.orders = append(s.orders, o)
	return o, nil
}
