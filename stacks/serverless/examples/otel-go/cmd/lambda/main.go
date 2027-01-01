// 注文とユーザ管理の API の Lambda ハンドラ。CloudFront の OAC が署名した
// Function URL のリクエストを受け取り、Aurora DSQL に接続して応答を返す。
//
// 起動時に 1 度だけ OpenTelemetry と DSQL の接続プールを作り、モジュールスコープに置く。
// 接続プールは実行環境の再利用のあいだ使い回す(ADR-0001)。
package main

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"example.com/orders-api/internal/httpapi"
	"example.com/orders-api/internal/order"
	"example.com/orders-api/internal/platform"
	"example.com/orders-api/internal/user"
)

// app はモジュールスコープに置く、実行環境で共有する状態。
type app struct {
	handler   http.Handler
	telemetry *platform.Telemetry
	closePool func()
}

var (
	once   sync.Once
	shared *app
	initErr error
)

// initApp は、OpenTelemetry の初期化、DSQL の接続プールの作成、ハンドラの組み立てを行う。
// DSQL_ENDPOINT が空なら、メモリの保存先で動かす(ローカル開発用)。
func initApp(ctx context.Context) (*app, error) {
	telemetry, err := platform.SetupOTel(ctx)
	if err != nil {
		return nil, err
	}

	ordersCreated, err := otel.Meter("example.com/orders-api").Int64Counter("orders.created",
		metric.WithDescription("作成した注文の件数"),
		metric.WithUnit("{order}"),
	)
	if err != nil {
		return nil, err
	}

	initialAdmin := user.NormalizeEmail(os.Getenv("INITIAL_ADMIN_EMAIL"))
	var userStore user.UserStore
	var orderStore order.Store
	closePool := func() {}
	if strings.TrimSpace(os.Getenv("DSQL_ENDPOINT")) == "" {
		userStore = user.NewMemoryStoreFromEnv(initialAdmin)
		orderStore = order.NewMemoryStore()
	} else {
		pool, err := platform.OpenDSQLPoolFromEnv(ctx)
		if err != nil {
			return nil, err
		}
		closePool = pool.Close
		userStore, err = user.NewPostgresStore(ctx, pool, initialAdmin)
		if err != nil {
			pool.Close()
			return nil, err
		}
		orderStore = order.NewPgStore(pool)
	}

	handler := otelhttp.NewHandler(
		httpapi.NewHandlerFromEnv(userStore, orderStore, ordersCreated),
		"orders-api",
	)
	return &app{handler: handler, telemetry: telemetry, closePool: closePool}, nil
}

// newHTTPRequest は、Function URL のリクエストを Go の http.Request に変える。
// CloudFront の振り分けでパスは書き換わらないので、/api/* のまま届く。
func newHTTPRequest(ctx context.Context, event events.LambdaFunctionURLRequest) (*http.Request, error) {
	method := event.RequestContext.HTTP.Method
	if method == "" {
		method = http.MethodGet
	}
	path := event.RawPath
	if path == "" {
		path = "/"
	}
	target := path
	if event.RawQueryString != "" {
		target += "?" + event.RawQueryString
	}

	body := strings.NewReader(event.Body)
	if event.IsBase64Encoded {
		raw, err := base64.StdEncoding.DecodeString(event.Body)
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(string(raw))
	}
	req := httptest.NewRequest(method, target, body).WithContext(ctx)
	// Host ヘッダは署名の対象になるため、Function URL のホストを入れる。
	if host := event.RequestContext.DomainName; host != "" {
		req.Host = host
	}
	for k, v := range event.Headers {
		req.Header.Set(k, v)
	}
	if event.RequestContext.HTTP.SourceIP != "" {
		req.RemoteAddr = event.RequestContext.HTTP.SourceIP
	}
	req.URL = &url.URL{
		Scheme:   "https",
		Host:     req.Host,
		Path:     path,
		RawQuery: event.RawQueryString,
	}
	return req, nil
}

// handle は Lambda の入口。リクエストを処理し、終わったらテレメトリを送り切る。
func handle(ctx context.Context, event events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	once.Do(func() {
		shared, initErr = initApp(context.Background())
	})
	if initErr != nil {
		slog.Error("初期化に失敗した", "error", initErr)
		return events.LambdaFunctionURLResponse{StatusCode: http.StatusInternalServerError}, nil
	}

	req, err := newHTTPRequest(ctx, event)
	if err != nil {
		return events.LambdaFunctionURLResponse{StatusCode: http.StatusBadRequest}, nil
	}
	rec := httptest.NewRecorder()
	shared.handler.ServeHTTP(rec, req)

	// Lambda の実行環境は呼び出しのあいだ眠る。バッファに残った分をここで送り切る。
	flushCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := shared.telemetry.Flush(flushCtx); err != nil {
		slog.Warn("テレメトリを送り切れなかった", "error", err)
	}

	headers := map[string]string{}
	for k := range rec.Header() {
		headers[k] = rec.Header().Get(k)
	}
	return events.LambdaFunctionURLResponse{
		StatusCode:      rec.Code,
		Headers:         headers,
		Body:            rec.Body.String(),
		IsBase64Encoded: false,
	}, nil
}

func main() {
	lambda.Start(handle)
}
