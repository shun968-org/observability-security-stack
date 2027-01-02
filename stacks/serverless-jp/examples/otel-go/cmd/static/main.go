// 静的配信の Lambda。API Gateway の GET / と GET /{proxy+} を受け取り、
// 非公開の S3 から SPA のファイルを読んで返す(ADR-0006)。
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"example.com/orders-api/internal/static"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		slog.Error("AWS の設定を読めない", "error", err)
		os.Exit(1)
	}
	h := static.NewHandler(
		static.NewS3Store(s3.NewFromConfig(cfg), os.Getenv("FRONTEND_BUCKET")),
		"https://cognito-idp."+cfg.Region+".amazonaws.com",
	)
	lambda.Start(h.Handle)
}
