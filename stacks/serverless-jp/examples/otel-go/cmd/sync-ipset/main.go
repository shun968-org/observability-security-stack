// EventBridge のスケジュールで 5 分ごとに起動し、DynamoDB の拒否中の IP を
// WAF の Deny IP セット(IPv4 と IPv6)に反映する Lambda(ADR-0010)。
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"

	"example.com/orders-api/internal/denylist"
)

// updateInterval は、WAF の更新系 API を続けて呼ぶときに空ける時間(上限は 1 秒に 1 回)。
const updateInterval = 1100 * time.Millisecond

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		slog.Error("AWS の設定を読めない", "error", err)
		os.Exit(1)
	}
	waf := wafv2.NewFromConfig(cfg)
	s := &denylist.Syncer{
		Lister: &denylist.DynamoDBStore{Client: dynamodb.NewFromConfig(cfg), Table: os.Getenv("DENY_TABLE")},
		IPv4:   &denylist.WAFIPSet{Client: waf, ID: os.Getenv("DENY_IPV4_SET_ID"), Name: os.Getenv("DENY_IPV4_SET_NAME")},
		IPv6:   &denylist.WAFIPSet{Client: waf, ID: os.Getenv("DENY_IPV6_SET_ID"), Name: os.Getenv("DENY_IPV6_SET_NAME")},
		Now:    time.Now,
		Wait: func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(updateInterval):
				return nil
			}
		},
	}
	lambda.Start(s.Handle)
}
