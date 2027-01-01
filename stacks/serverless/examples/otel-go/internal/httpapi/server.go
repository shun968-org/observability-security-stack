// Package httpapi は HTTP の入口。ルーティング、リクエストの解釈、応答の書き出しだけを行い、
// ユーザ管理のルールは user パッケージの Service に任せる。
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/metric"

	"example.com/orders-api/internal/auth"
	"example.com/orders-api/internal/order"
	"example.com/orders-api/internal/user"
)

// api はハンドラが共有する状態。
type api struct {
	svc    *user.Service
	orders *order.Service
}

// NewHandlerFromEnv は、環境変数 AUTH_DEFAULT_EMAIL を読んでハンドラを作る。
// 招待メールはserverless 構成では送らない(NoopInviteMailer)。
func NewHandlerFromEnv(store user.UserStore, orderStore order.Store, ordersCreated metric.Int64Counter) http.Handler {
	return NewHandler(store, orderStore, ordersCreated, user.NormalizeEmail(os.Getenv("AUTH_DEFAULT_EMAIL")), user.NoopInviteMailer{})
}

// NewHandler はルートを登録し、認証・認可のミドルウェアで包んだハンドラを返す。
// defaultEmail は X-User-Email ヘッダがないときだけ使う(AUTH_DEFAULT_EMAIL。検証用)。
func NewHandler(store user.UserStore, orderStore order.Store, ordersCreated metric.Int64Counter, defaultEmail string, mailer user.InviteMailer) http.Handler {
	a := &api{
		svc:    user.NewService(store, mailer),
		orders: order.NewService(orderStore, ordersCreated),
	}

	mux := http.NewServeMux()
	// ヘルスチェックは ALB がコンテナに直接 /healthz を叩くので、/api の外に置く。
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/me", a.handleMe)
	mux.HandleFunc("GET /api/orders", a.handleListOrders)
	mux.HandleFunc("POST /api/orders", a.handleCreateOrder)
	mux.HandleFunc("GET /api/users", a.handleListUsers)
	mux.HandleFunc("PUT /api/users/{email}", a.handleUpsertUser)
	mux.HandleFunc("POST /api/users/{email}/invite", a.handleResendInvite)
	mux.HandleFunc("PUT /api/users/{email}/groups/{group}", a.handleAddToGroup)
	mux.HandleFunc("DELETE /api/users/{email}/groups/{group}", a.handleRemoveFromGroup)
	mux.HandleFunc("DELETE /api/users/{email}", a.handleDeleteUser)

	return auth.Middleware(store, defaultEmail, mux)
}

// actor は、context の Identity を user パッケージの Actor に変える。
func actor(ctx context.Context) user.Actor {
	id, _ := auth.IdentityFromContext(ctx)
	return user.Actor{Email: id.Email, Role: id.Role, Groups: id.Groups}
}

// writeJSON は JSON をレスポンスに書く。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeUserError は、user パッケージのエラーを HTTP の応答に変える。true を返したら応答済み。
// どれにも当てはまらないエラーは、ログに残して 500 にする。
func writeUserError(ctx context.Context, w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, user.ErrForbidden):
		http.Error(w, user.ErrForbidden.Error(), http.StatusForbidden)
	case errors.Is(err, user.ErrNotFound):
		http.Error(w, "ユーザがいない", http.StatusNotFound)
	case errors.Is(err, user.ErrNotMember):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, user.ErrSelfRoleChange), errors.Is(err, user.ErrSelfRemoveFromGroup), errors.Is(err, user.ErrLastAdmin):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, user.ErrMailFailed):
		http.Error(w, err.Error(), http.StatusBadGateway)
	default:
		slog.ErrorContext(ctx, "ユーザの操作に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
	}
	return true
}

// handleMe は認証済みのユーザの email、role、所属グループを返す。全ロールで呼べる。
func (a *api) handleMe(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFromContext(r.Context())
	groups := append([]string(nil), id.Groups...)
	slices.Sort(groups)
	if groups == nil {
		groups = []string{}
	}
	writeJSON(w, http.StatusOK, userResponse{Email: id.Email, Role: id.Role, Groups: groups})
}

// handleListOrders は注文の一覧を返す。viewer 以上が必要。
func (a *api) handleListOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := a.orders.List(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "注文の一覧の取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

// handleCreateOrder は注文を作る。operator 以上が必要。
func (a *api) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Item string `json:"item"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		http.Error(w, "リクエストの JSON を解釈できない", http.StatusBadRequest)
		return
	}
	item := strings.TrimSpace(body.Item)
	if item == "" {
		http.Error(w, "item が空", http.StatusBadRequest)
		return
	}

	o, err := a.orders.Create(r.Context(), item)
	if err != nil {
		slog.ErrorContext(r.Context(), "注文の保存に失敗した", "error", err)
		http.Error(w, "保存に失敗した", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": o.ID, "item": o.Item})
}

// userResponse はユーザ管理 API が返す形。email、role、所属グループを返す。
type userResponse struct {
	Email  string    `json:"email"`
	Role   user.Role `json:"role"`
	Groups []string  `json:"groups"`
}

// upsertUserResponse はユーザ登録(PUT /api/users/{email})の応答。
// invite_sent は招待メールを送れたか。新規登録のときだけ入り、既存ユーザの更新では省略する。
type upsertUserResponse struct {
	Email      string    `json:"email"`
	Role       user.Role `json:"role"`
	Groups     []string  `json:"groups"`
	InviteSent *bool     `json:"invite_sent,omitempty"`
}

// handleResendInvite は、登録済みのユーザに招待メールを送り直す。admin のみ。
func (a *api) handleResendInvite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := user.NormalizeEmail(r.PathValue("email"))
	if email == "" {
		http.Error(w, "email が空", http.StatusBadRequest)
		return
	}
	u, err := a.svc.ResendInvite(ctx, email)
	if err != nil {
		if errors.Is(err, user.ErrMailFailed) {
			slog.ErrorContext(ctx, "招待メールの送信に失敗した", "target_email", email, "error", err)
		}
		writeUserError(ctx, w, err)
		return
	}
	caller := actor(ctx)
	slog.InfoContext(ctx, "招待メールを送信した", "actor_email", caller.Email, "target_email", email, "role", string(u.Role))
	writeJSON(w, http.StatusOK, map[string]any{"email": email, "invite_sent": true})
}

// handleListUsers は users の一覧を返す。
// admin は全ユーザ、manager は自分とグループを共有するユーザだけを返す。
func (a *api) handleListUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	users, err := a.svc.ListVisible(ctx, actor(ctx))
	if err != nil {
		writeUserError(ctx, w, err)
		return
	}
	out := make([]userResponse, 0, len(users))
	for _, u := range users {
		out = append(out, userResponse{Email: u.Email, Role: u.Role, Groups: u.Groups})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

// handleUpsertUser はユーザの登録・ロール変更をする。ルールは user.Service.Upsert にある。
func (a *api) handleUpsertUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := user.NormalizeEmail(r.PathValue("email"))
	if email == "" {
		http.Error(w, "email が空", http.StatusBadRequest)
		return
	}

	var body struct {
		Role user.Role `json:"role"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		http.Error(w, "リクエストの JSON を解釈できない", http.StatusBadRequest)
		return
	}
	if !body.Role.Valid() {
		http.Error(w, "role は admin / manager / operator / viewer のいずれか", http.StatusBadRequest)
		return
	}

	caller := actor(ctx)
	res, err := a.svc.Upsert(ctx, caller, email, body.Role)
	if err != nil {
		writeUserError(ctx, w, err)
		return
	}
	slog.InfoContext(ctx, "ユーザのロールを変更した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"old_role", string(res.OldRole),
		"new_role", string(body.Role),
	)
	writeJSON(w, http.StatusOK, upsertUserResponse{Email: email, Role: body.Role, Groups: res.User.Groups, InviteSent: res.InviteSent})
}

// handleAddToGroup はユーザをグループに追加する。admin のみ。
func (a *api) handleAddToGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := user.NormalizeEmail(r.PathValue("email"))
	group := strings.TrimSpace(r.PathValue("group"))
	if email == "" || group == "" {
		http.Error(w, "email か group が空", http.StatusBadRequest)
		return
	}

	if err := a.svc.AddToGroup(ctx, email, group); err != nil {
		writeUserError(ctx, w, err)
		return
	}
	caller := actor(ctx)
	slog.InfoContext(ctx, "ユーザをグループに追加した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"group", group,
	)
	w.WriteHeader(http.StatusNoContent)
}

// handleRemoveFromGroup はユーザをグループから除籍する(ユーザ自体は消さない)。
// ルールは user.Service.RemoveFromGroup にある。
func (a *api) handleRemoveFromGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := user.NormalizeEmail(r.PathValue("email"))
	group := strings.TrimSpace(r.PathValue("group"))
	if email == "" || group == "" {
		http.Error(w, "email か group が空", http.StatusBadRequest)
		return
	}

	caller := actor(ctx)
	target, err := a.svc.RemoveFromGroup(ctx, caller, email, group)
	if err != nil {
		writeUserError(ctx, w, err)
		return
	}
	slog.InfoContext(ctx, "ユーザをグループから除籍した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"target_role", string(target.Role),
		"group", group,
	)
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteUser はユーザ自体を削除する。admin のみ。最後の admin は削除できない。
func (a *api) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := user.NormalizeEmail(r.PathValue("email"))
	if email == "" {
		http.Error(w, "email が空", http.StatusBadRequest)
		return
	}

	u, err := a.svc.Delete(ctx, email)
	if err != nil {
		writeUserError(ctx, w, err)
		return
	}
	caller := actor(ctx)
	slog.InfoContext(ctx, "ユーザを削除した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"target_role", string(u.Role),
	)
	w.WriteHeader(http.StatusNoContent)
}
