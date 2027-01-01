package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"example.com/orders-api/internal/order"
	"example.com/orders-api/internal/user"
)

func TestOrdersListReturnsCreatedOrder(t *testing.T) {
	// Arrange
	h := newTestHandler(t, map[string]user.Role{
		"operator@example.com": user.RoleOperator,
		"viewer@example.com":   user.RoleViewer,
	}, nil)

	// Act & Assert: 注文が無くても 200 で空の配列を返す。
	rec := do(t, h, http.MethodGet, "/api/orders", "viewer@example.com", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("注文が無くても GET /api/orders は 200 のはず: got %d", rec.Code)
	}
	var empty struct {
		Orders []order.Order `json:"orders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if empty.Orders == nil || len(empty.Orders) != 0 {
		t.Fatalf("注文が無いときは空の配列を返すはず: %s", rec.Body.String())
	}

	// Act: 1 件目を作る。
	rec = do(t, h, http.MethodPost, "/api/orders", "operator@example.com", `{"item":"りんご"}`)

	// Assert: 201 で id と item を返す。
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/orders は 201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	var created struct {
		ID   string `json:"id"`
		Item string `json:"item"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if created.ID != "A-001" || created.Item != "りんご" {
		t.Fatalf("作成した注文の id と item が返るはず: %+v", created)
	}

	// Act: 2 件目を作る。id は連番になる。
	rec = do(t, h, http.MethodPost, "/api/orders", "operator@example.com", `{"item":"みかん"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("2 件目の POST /api/orders は 201 のはず: got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if created.ID != "A-002" || created.Item != "みかん" {
		t.Fatalf("2 件目は A-002 のはず: %+v", created)
	}

	// Act: 一覧を取得する。
	rec = do(t, h, http.MethodGet, "/api/orders", "viewer@example.com", "")

	// Assert: {"orders":[...]} の形で 2 件返る。
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/orders は 200 のはず: got %d", rec.Code)
	}
	var body struct {
		Orders []order.Order `json:"orders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if len(body.Orders) != 2 || body.Orders[0].ID != "A-001" || body.Orders[0].Item != "りんご" ||
		body.Orders[1].ID != "A-002" || body.Orders[1].Item != "みかん" {
		t.Fatalf("作成した注文が順に返るはず: %+v", body.Orders)
	}
}

func TestCreateOrderRejectsEmptyItem(t *testing.T) {
	// Arrange
	h := newTestHandler(t, map[string]user.Role{"operator@example.com": user.RoleOperator}, nil)
	cases := []struct {
		name string
		body string
	}{
		{"item が空", `{"item":""}`},
		{"item が空白だけ", `{"item":"   "}`},
		{"item がない", `{}`},
		{"壊れた JSON", `{"item":`},
		{"知らない項目を含む", `{"item":"りんご","extra":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			rec := do(t, h, http.MethodPost, "/api/orders", "operator@example.com", tc.body)

			// Assert
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}

	// Assert: 失敗したリクエストで注文は増えない。
	rec := do(t, h, http.MethodGet, "/api/orders", "operator@example.com", "")
	var body struct {
		Orders []order.Order `json:"orders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if len(body.Orders) != 0 {
		t.Fatalf("失敗した POST で注文は作られないはず: %+v", body.Orders)
	}
}
