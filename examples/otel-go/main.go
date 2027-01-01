// OpenTelemetry の SDK を Go の API に組み込む最小の例。
// 送り先は OTLP の受け口(Collector)だけを知り、X-Ray や AMP は知らない。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// setupOTel は、トレースとメトリクスの Provider を作り、グローバルに登録する。
// 戻り値の shutdown は、終了時にバッファに残ったデータを送り切るために呼ぶ。
func setupOTel(ctx context.Context) (shutdown func(context.Context) error, err error) {
	// どのサービスのデータかを表す属性。service.name は必ず付ける。
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("orders-api"),
			semconv.ServiceVersion("0.1.0"),
		),
	)
	if err != nil {
		return nil, err
	}

	// 送り先は環境変数 OTEL_EXPORTER_OTLP_ENDPOINT で決まる(既定は localhost:4317)。
	// 同じタスクのサイドカーの Collector に送るので、コードに送り先を書かない。
	traceExporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		// まとめて送る。1 件ずつ送ると通信が増える。
		sdktrace.WithBatcher(traceExporter),
		// サンプリングはコードに書かず、環境変数で決める。
		// 例: OTEL_TRACES_SAMPLER=parentbased_traceidratio, OTEL_TRACES_SAMPLER_ARG=0.1
	)

	metricExporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, errors.Join(err, tp.Shutdown(ctx))
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		// 一定の間隔で集計し、Collector に送る。
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(30*time.Second))),
	)

	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	// サービスをまたいでトレースをつなぐため、W3C Trace Context のヘッダーを使う。
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}

var (
	tracer = otel.Tracer("example.com/orders-api")
	meter  = otel.Meter("example.com/orders-api")
)

func main() {
	// -seed を付けたときだけ、マイグレーションの後に統合テスト用の seed.sql を適用する。
	seed := flag.Bool("seed", false, "統合テスト用に seed.sql を適用する")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := setupOTel(ctx)
	if err != nil {
		slog.Error("OpenTelemetry の初期化に失敗した", "error", err)
		os.Exit(1)
	}
	defer func() {
		// ECS はタスクを止めるとき SIGTERM を送る。猶予のうちに送り切る。
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdown(c); err != nil {
			slog.Error("OpenTelemetry の終了に失敗した", "error", err)
		}
	}()

	ordersCreated, err := meter.Int64Counter("orders.created",
		metric.WithDescription("作成した注文の件数"),
		metric.WithUnit("{order}"),
	)
	if err != nil {
		slog.Error("メトリクスの作成に失敗した", "error", err)
		os.Exit(1)
	}

	// ユーザの保存先を用意する。DATABASE_DSN と DB_HOST が空ならメモリ実装になる。
	store, closeStore, err := openUserStore(ctx, *seed)
	if err != nil {
		slog.Error("ユーザの保存先の初期化に失敗した", "error", err)
		os.Exit(1)
	}
	defer closeStore()

	// otelhttp がリクエストごとにスパンを作り、HTTP のメトリクスも記録する。
	// 受け取ったリクエストに traceparent ヘッダーがあれば、そのトレースの続きにする。
	srv := &http.Server{
		Addr:    ":8080",
		Handler: otelhttp.NewHandler(newHandler(store, ordersCreated), "orders-api"),
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("サーバーが止まった", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(c)
}

// order は GET /api/orders で返す注文。サンプルなのでメモリ上のスライスに置く。
type order struct {
	ID        string    `json:"id"`
	Item      string    `json:"item"`
	CreatedAt time.Time `json:"-"`
}

// api はハンドラが共有する状態。
type api struct {
	store         UserStore
	ordersCreated metric.Int64Counter
	mailer        InviteMailer

	mu      sync.Mutex
	orders  []order
	nextSeq int
}

// newHandler は環境変数 AUTH_DEV_EMAIL と招待メールの設定を読んでハンドラを作る。
func newHandler(store UserStore, ordersCreated metric.Int64Counter) http.Handler {
	mailer, err := newInviteMailer(context.Background())
	if err != nil {
		// 招待メールが送れなくても、ユーザの登録自体はできるようにする。
		slog.Error("招待メールの送り方の初期化に失敗した。招待メールは送らない", "error", err)
		mailer = noopInviteMailer{}
	}
	return newHandlerWithDeps(store, ordersCreated, normalizeEmail(os.Getenv("AUTH_DEV_EMAIL")), mailer, oidcVerifierFromEnv())
}

// newHandlerWithDevEmail は招待メールを送らないハンドラを作る。テストで使う。
func newHandlerWithDevEmail(store UserStore, ordersCreated metric.Int64Counter, devEmail string) http.Handler {
	return newHandlerWithDeps(store, ordersCreated, devEmail, noopInviteMailer{}, nil)
}

// newHandlerWithDeps はルートを登録し、認証・認可のミドルウェアで包んだハンドラを返す。
// devEmail はローカル開発専用の AUTH_DEV_EMAIL の値。ヘッダがないときだけ使う。
// verifier が nil なら x-amzn-oidc-data の署名を検証しない(ローカル開発)。
func newHandlerWithDeps(store UserStore, ordersCreated metric.Int64Counter, devEmail string, mailer InviteMailer, verifier *oidcVerifier) http.Handler {
	a := &api{store: store, ordersCreated: ordersCreated, mailer: mailer}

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

	return authzMiddleware(store, devEmail, verifier, mux)
}

// handleMe は認証済みのユーザの email、role、所属グループを返す。全ロールで呼べる。
func (a *api) handleMe(w http.ResponseWriter, r *http.Request) {
	id, _ := identityFromContext(r.Context())
	groups := append([]string(nil), id.Groups...)
	slices.Sort(groups)
	if groups == nil {
		groups = []string{}
	}
	writeJSON(w, http.StatusOK, userResponse{Email: id.Email, Role: id.Role, Groups: groups})
}

// handleListOrders は注文の一覧を返す。viewer 以上が必要。
func (a *api) handleListOrders(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	orders := append([]order(nil), a.orders...)
	a.mu.Unlock()
	if orders == nil {
		orders = []order{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

// handleCreateOrder は注文を作る。operator 以上が必要。
func (a *api) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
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

	// 連番の id はロックの中で決め、同時に来ても重複しないようにする。
	a.mu.Lock()
	a.nextSeq++
	id := fmt.Sprintf("A-%03d", a.nextSeq)
	a.mu.Unlock()

	if err := saveOrder(ctx, id); err != nil {
		http.Error(w, "保存に失敗した", http.StatusInternalServerError)
		return
	}
	a.ordersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("channel", "web")))

	a.mu.Lock()
	a.orders = append(a.orders, order{ID: id, Item: item, CreatedAt: time.Now().UTC()})
	a.mu.Unlock()

	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "item": item})
}

// userResponse はユーザ管理 API が返す形。email、role、所属グループを返す。
type userResponse struct {
	Email  string   `json:"email"`
	Role   Role     `json:"role"`
	Groups []string `json:"groups"`
}

// upsertUserResponse はユーザ登録(PUT /api/users/{email})の応答。
// invite_sent は招待メールを送れたか。新規登録のときだけ入り、既存ユーザの更新では省略する。
type upsertUserResponse struct {
	Email      string   `json:"email"`
	Role       Role     `json:"role"`
	Groups     []string `json:"groups"`
	InviteSent *bool    `json:"invite_sent,omitempty"`
}

// handleResendInvite は、登録済みのユーザに招待メールを送り直す。admin のみ。
func (a *api) handleResendInvite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := normalizeEmail(r.PathValue("email"))
	if email == "" {
		http.Error(w, "email が空", http.StatusBadRequest)
		return
	}
	user, err := a.store.Get(ctx, email)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "ユーザがいない", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}
	if a.mailer == nil {
		http.Error(w, "招待メールを送信できなかった", http.StatusBadGateway)
		return
	}
	if err := a.mailer.SendInvite(ctx, user.Email, user.Role); err != nil {
		slog.ErrorContext(ctx, "招待メールの送信に失敗した", "target_email", email, "error", err)
		http.Error(w, "招待メールを送信できなかった", http.StatusBadGateway)
		return
	}
	caller, _ := identityFromContext(ctx)
	slog.InfoContext(ctx, "招待メールを送信した", "actor_email", caller.Email, "target_email", email, "role", string(user.Role))
	writeJSON(w, http.StatusOK, map[string]any{"email": email, "invite_sent": true})
}

// handleListUsers は users の一覧を返す。
// admin は全ユーザ、manager は自分とグループを共有するユーザだけを返す。
func (a *api) handleListUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caller, _ := identityFromContext(ctx)
	users, err := a.store.List(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "ユーザの一覧の取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}
	out := make([]userResponse, 0, len(users))
	for _, u := range users {
		// manager には共有グループのあるユーザだけを見せる。
		if caller.Role != RoleAdmin && !sharesGroup(caller.Groups, u.Groups) {
			continue
		}
		out = append(out, userResponse{Email: u.Email, Role: u.Role, Groups: u.Groups})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

// handleUpsertUser はユーザの登録・ロール変更をする。
// admin は全ユーザのロールを変更でき、未登録の email は登録する。
// manager は共有グループのある viewer / operator だけを viewer / operator に変更できる。
func (a *api) handleUpsertUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := normalizeEmail(r.PathValue("email"))
	if email == "" {
		http.Error(w, "email が空", http.StatusBadRequest)
		return
	}

	var body struct {
		Role Role `json:"role"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		http.Error(w, "リクエストの JSON を解釈できない", http.StatusBadRequest)
		return
	}
	if !body.Role.valid() {
		http.Error(w, "role は admin / manager / operator / viewer のいずれか", http.StatusBadRequest)
		return
	}

	caller, _ := identityFromContext(ctx)
	// 自分自身のロールは誰も変更できない。
	if email == caller.Email {
		http.Error(w, "自分自身のロールは変更できない", http.StatusBadRequest)
		return
	}

	existing, err := a.store.Get(ctx, email)
	found := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}

	switch caller.Role {
	case RoleAdmin:
		// admin は全ユーザのロールを変更できる。自分自身は上で 400 にしているので、
		// 最後の admin が自分を降格することはない。
	case RoleManager:
		// manager は未登録のユーザを登録できない。
		if !found {
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
		// 共有グループがなければ変更できない。
		if !sharesGroup(caller.Groups, existing.Groups) {
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
		// 変更できるのは viewer と operator だけ。admin / manager には触れない。
		if existing.Role != RoleViewer && existing.Role != RoleOperator {
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
		// 付与できるのも viewer と operator だけ。
		if body.Role != RoleViewer && body.Role != RoleOperator {
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
	default:
		http.Error(w, "権限がない", http.StatusForbidden)
		return
	}

	oldRole := Role("")
	groups := []string{}
	if found {
		oldRole = existing.Role
		groups = existing.Groups
	}
	if err := a.store.Upsert(ctx, email, body.Role); err != nil {
		slog.ErrorContext(ctx, "ユーザの保存に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}
	slog.InfoContext(ctx, "ユーザのロールを変更した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"old_role", string(oldRole),
		"new_role", string(body.Role),
	)
	// 新しく登録したときだけ招待メールを送る。ロール変更では送らない。
	// メールが送れなくても登録はできているので、成功として返し、成否を invite_sent で伝える。
	var inviteSent *bool
	if !found {
		sent := false
		if a.mailer != nil {
			if err := a.mailer.SendInvite(ctx, email, body.Role); err != nil {
				slog.ErrorContext(ctx, "招待メールの送信に失敗した", "target_email", email, "error", err)
			} else {
				sent = true
				slog.InfoContext(ctx, "招待メールを送信した", "actor_email", caller.Email, "target_email", email, "role", string(body.Role))
			}
		}
		inviteSent = &sent
	}
	writeJSON(w, http.StatusOK, upsertUserResponse{Email: email, Role: body.Role, Groups: groups, InviteSent: inviteSent})
}

// handleAddToGroup はユーザをグループに追加する。admin のみ。
func (a *api) handleAddToGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := normalizeEmail(r.PathValue("email"))
	group := strings.TrimSpace(r.PathValue("group"))
	if email == "" || group == "" {
		http.Error(w, "email か group が空", http.StatusBadRequest)
		return
	}

	if _, err := a.store.Get(ctx, email); err != nil {
		if errors.Is(err, ErrNotFound) {
			http.Error(w, "ユーザがいない", http.StatusNotFound)
			return
		}
		slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}

	if err := a.store.AddToGroup(ctx, email, group); err != nil {
		slog.ErrorContext(ctx, "グループへの追加に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}

	caller, _ := identityFromContext(ctx)
	slog.InfoContext(ctx, "ユーザをグループに追加した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"group", group,
	)
	w.WriteHeader(http.StatusNoContent)
}

// handleRemoveFromGroup はユーザをグループから除籍する(ユーザ自体は消さない)。
// admin は任意のグループから、manager は自分も所属するグループから viewer / operator だけを
// 除籍できる。自分自身は除籍できない。
func (a *api) handleRemoveFromGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email := normalizeEmail(r.PathValue("email"))
	group := strings.TrimSpace(r.PathValue("group"))
	if email == "" || group == "" {
		http.Error(w, "email か group が空", http.StatusBadRequest)
		return
	}

	caller, _ := identityFromContext(ctx)
	// 自分自身の除籍は誰もできない。
	if email == caller.Email {
		http.Error(w, "自分自身をグループから除籍することはできない", http.StatusBadRequest)
		return
	}

	target, err := a.store.Get(ctx, email)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "ユーザがいない", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}

	switch caller.Role {
	case RoleAdmin:
		// admin は任意のグループから除籍できる。
	case RoleManager:
		// manager は自分も所属するグループからだけ除籍できる。
		if !caller.hasGroup(group) {
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
		// 除籍できるのは viewer と operator だけ。admin / manager には触れない。
		if target.Role != RoleViewer && target.Role != RoleOperator {
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
	default:
		http.Error(w, "権限がない", http.StatusForbidden)
		return
	}

	if err := a.store.RemoveFromGroup(ctx, email, group); err != nil {
		if errors.Is(err, ErrNotFound) {
			http.Error(w, "グループに所属していない", http.StatusNotFound)
			return
		}
		slog.ErrorContext(ctx, "グループからの除籍に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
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
	email := normalizeEmail(r.PathValue("email"))
	if email == "" {
		http.Error(w, "email が空", http.StatusBadRequest)
		return
	}

	u, err := a.store.Get(ctx, email)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "ユーザがいない", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}

	if u.Role == RoleAdmin {
		n, err := a.store.CountAdmins(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "admin の人数の取得に失敗した", "error", err)
			http.Error(w, "サーバーエラー", http.StatusInternalServerError)
			return
		}
		if n <= 1 {
			http.Error(w, "最後の admin は削除できない", http.StatusBadRequest)
			return
		}
	}

	if err := a.store.Delete(ctx, email); err != nil {
		slog.ErrorContext(ctx, "ユーザの削除に失敗した", "error", err)
		http.Error(w, "サーバーエラー", http.StatusInternalServerError)
		return
	}

	caller, _ := identityFromContext(ctx)
	slog.InfoContext(ctx, "ユーザを削除した",
		"actor_email", caller.Email,
		"actor_role", string(caller.Role),
		"target_email", email,
		"target_role", string(u.Role),
	)
	w.WriteHeader(http.StatusNoContent)
}

// writeJSON は JSON をレスポンスに書く。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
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
