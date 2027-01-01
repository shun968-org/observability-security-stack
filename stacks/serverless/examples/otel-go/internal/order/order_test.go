package order

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
)

func TestServiceCreateAndList(t *testing.T) {
	// Arrange
	svc := NewService(NewMemoryStore(), nil)
	ctx := context.Background()

	// Act: 1 件目と 2 件目を作る。
	first, err := svc.Create(ctx, "りんご")
	if err != nil {
		t.Fatalf("作成できるはず: %v", err)
	}
	second, err := svc.Create(ctx, "みかん")
	if err != nil {
		t.Fatalf("作成できるはず: %v", err)
	}
	list, err := svc.List(ctx)

	// Assert
	if err != nil {
		t.Fatalf("一覧を取得できるはず: %v", err)
	}
	if first.ID != "A-001" || second.ID != "A-002" {
		t.Fatalf("id は連番のはず: first=%s second=%s", first.ID, second.ID)
	}
	if len(list) != 2 || list[0].Item != "りんご" || list[1].Item != "みかん" {
		t.Fatalf("作った順に返るはず: %+v", list)
	}
}

func TestServiceCreateRejectsEmptyItem(t *testing.T) {
	// Arrange
	svc := NewService(NewMemoryStore(), nil)

	// Act
	_, err := svc.Create(context.Background(), "")

	// Assert
	if !errors.Is(err, ErrEmptyItem) {
		t.Fatalf("ErrEmptyItem のはず: got %v", err)
	}
}

// failingStore は Store のテスト用の実装。常にエラーを返す。
type failingStore struct{ err error }

func (s failingStore) List(context.Context) ([]Order, error) { return nil, s.err }
func (s failingStore) Create(context.Context, string) (Order, error) {
	return Order{}, s.err
}

func TestServicePropagatesStoreError(t *testing.T) {
	// Arrange
	boom := errors.New("テスト用のエラー")
	svc := NewService(failingStore{err: boom}, nil)

	// Act
	_, createErr := svc.Create(context.Background(), "りんご")
	_, listErr := svc.List(context.Background())

	// Assert
	if !errors.Is(createErr, boom) || !errors.Is(listErr, boom) {
		t.Fatalf("保存先のエラーをそのまま返すはず: create=%v list=%v", createErr, listErr)
	}
}

func TestServiceCreateDoesNotLogAtInfoLevel(t *testing.T) {
	// Arrange: 注文の保存はリクエストごとに起きるので、Info レベルではログを出さない。
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	svc := NewService(NewMemoryStore(), nil)

	// Act
	if _, err := svc.Create(context.Background(), "りんご"); err != nil {
		t.Fatalf("作成できるはず: %v", err)
	}

	// Assert
	if buf.Len() != 0 {
		t.Fatalf("Info レベルでは注文ごとのログを出さないはず: %s", buf.String())
	}
}
