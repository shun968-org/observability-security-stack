// WAF のログ(Block だけ)を CloudWatch Logs のサブスクリプションフィルタから受け取り、
// 送信元 IP ごとのブロック回数を DynamoDB に記録する Lambda(ADR-0010)。
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"example.com/orders-api/internal/denylist"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		slog.Error("AWS の設定を読めない", "error", err)
		os.Exit(1)
	}
	r := &denylist.Recorder{
		Store:      &denylist.DynamoDBStore{Client: dynamodb.NewFromConfig(cfg), Table: os.Getenv("DENY_TABLE")},
		Policy:     denylist.DefaultPolicy,
		DenyRuleID: os.Getenv("DENY_RULE_ID"),
		Now:        time.Now,
	}
	lambda.Start(r.Handle)
}
