// 注文とユーザ管理の API の Lambda。API Gateway の REST API(ANY /api/{proxy+})の
// Lambda プロキシ統合のイベントを受け取り、Aurora DSQL に接続して応答を返す。
//
// 起動時に 1 度だけ OpenTelemetry と DSQL の接続プールを作り、
// 実行環境の再利用のあいだ使い回す(ADR-0001)。
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"example.com/orders-api/internal/auth"
	"example.com/orders-api/internal/httpapi"
	"example.com/orders-api/internal/order"
	"example.com/orders-api/internal/platform"
	"example.com/orders-api/internal/user"
)

// flushTimeout は、応答の前にテレメトリを送り切るのを待つ上限。
const flushTimeout = 2 * time.Second

// app は実行環境で共有する状態。
type app struct {
	handler http.Handler
	flush   func(context.Context) error
}

// newApp は、OpenTelemetry の初期化、DSQL の接続プールの作成、ハンドラの組み立てを行う。
// DSQL_ENDPOINT が空なら、メモリの保存先で動かす(ローカルの確認用)。
func newApp(ctx context.Context) (*app, error) {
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

	var userStore user.UserStore
	var orderStore order.Store
	if strings.TrimSpace(os.Getenv("DSQL_ENDPOINT")) == "" {
		userStore = user.NewMemoryStoreFromEnv(os.Getenv("INITIAL_ADMIN_EMAIL"))
		orderStore = order.NewMemoryStore()
	} else {
		pool, err := platform.OpenDSQLPoolFromEnv(ctx)
		if err != nil {
			return nil, err
		}
		userStore = user.NewPostgresStore(pool)
		orderStore = order.NewPgStore(pool)
	}

	handler := httpapi.Instrument(
		httpapi.NewHandler(userStore, orderStore, ordersCreated))
	return &app{handler: handler, flush: telemetry.Flush}, nil
}

// newHTTPRequest は、プロキシ統合のイベントを Go の http.Request に変える。
// ユーザは requestContext.authorizer のクレームから決め、HTTP のヘッダからは決めない。
func newHTTPRequest(ctx context.Context, event events.APIGatewayProxyRequest) (*http.Request, error) {
	// パスに入る email は %40 のようにエスケープされて届く。復号した値を Path に、
	// 届いた値を RawPath に入れ、%2F を区切りと取り違えないようにする。
	path, err := url.PathUnescape(event.Path)
	if err != nil {
		return nil, fmt.Errorf("パスを解釈できない: %w", err)
	}
	u := &url.URL{
		Scheme:   "https",
		Host:     event.RequestContext.DomainName,
		Path:     path,
		RawPath:  event.Path,
		RawQuery: url.Values(event.MultiValueQueryStringParameters).Encode(),
	}

	body := []byte(event.Body)
	if event.IsBase64Encoded {
		if body, err = base64.StdEncoding.DecodeString(event.Body); err != nil {
			return nil, fmt.Errorf("本文を復号できない: %w", err)
		}
	}

	ctx = auth.WithClaims(ctx, auth.ClaimsFromAuthorizer(event.RequestContext.Authorizer))
	req, err := http.NewRequestWithContext(ctx, event.HTTPMethod, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, vs := range event.MultiValueHeaders {
		// トークンは API Gateway が検証済みで、アプリでは使わない。ログなどに漏れないよう渡さない。
		if strings.EqualFold(k, "Authorization") {
			continue
		}
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	return req, nil
}

// handle は Lambda の入口。リクエストを処理し、応答の前にテレメトリを送り切る。
// 実行環境は応答のあとに止まるので、残すと次の呼び出しまで届かない。
func (a *app) handle(ctx context.Context, event events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	req, err := newHTTPRequest(ctx, event)
	if err != nil {
		return events.APIGatewayProxyResponse{StatusCode: http.StatusBadRequest}, nil
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)

	flushCtx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	if err := a.flush(flushCtx); err != nil {
		slog.Warn("テレメトリを送り切れなかった", "error", err)
	}

	header := rec.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Strict-Transport-Security", "max-age=31536000")
	return events.APIGatewayProxyResponse{
		StatusCode:        rec.Code,
		MultiValueHeaders: header,
		Body:              rec.Body.String(),
	}, nil
}

func main() {
	slog.SetDefault(slog.New(platform.NewLogHandler(os.Stdout)))
	a, err := newApp(context.Background())
	if err != nil {
		slog.Error("初期化に失敗した", "error", err)
		os.Exit(1)
	}
	lambda.Start(a.handle)
}
