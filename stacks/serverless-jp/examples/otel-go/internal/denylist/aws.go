package denylist

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

// DynamoDBAPI は、使う DynamoDB の操作。
type DynamoDBAPI interface {
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	dynamodb.ScanAPIClient
}

// DynamoDBStore は RecordStore と DeniedLister の DynamoDB 実装。
//
// 項目: ip(キー)、recent(ブロックされた時刻。ミリ秒)、count(recent の件数)、
// lastBlockedAt(秒)、denied、expiresAt(秒。TTL)、version。
type DynamoDBStore struct {
	Client DynamoDBAPI
	Table  string
}

func number(n int64) *ddbtypes.AttributeValueMemberN {
	return &ddbtypes.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

func parseNumber(v ddbtypes.AttributeValue) (int64, error) {
	n, ok := v.(*ddbtypes.AttributeValueMemberN)
	if !ok {
		return 0, fmt.Errorf("数値の属性がない")
	}
	return strconv.ParseInt(n.Value, 10, 64)
}

// Get は IP の記録を読む。競合を減らすため、強い整合性で読む。
func (s *DynamoDBStore) Get(ctx context.Context, ip string) (Entry, error) {
	out, err := s.Client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      &s.Table,
		Key:            map[string]ddbtypes.AttributeValue{"ip": &ddbtypes.AttributeValueMemberS{Value: ip}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return Entry{}, err
	}
	if len(out.Item) == 0 {
		return Entry{IP: ip}, nil
	}
	return entryFromItem(out.Item)
}

func entryFromItem(item map[string]ddbtypes.AttributeValue) (Entry, error) {
	ip, ok := item["ip"].(*ddbtypes.AttributeValueMemberS)
	if !ok {
		return Entry{}, fmt.Errorf("ip の属性がない")
	}
	e := Entry{IP: ip.Value}
	if d, ok := item["denied"].(*ddbtypes.AttributeValueMemberBOOL); ok {
		e.Denied = d.Value
	}
	expires, err := parseNumber(item["expiresAt"])
	if err != nil {
		return Entry{}, fmt.Errorf("expiresAt: %w", err)
	}
	e.ExpiresAt = time.Unix(expires, 0)
	if e.Version, err = parseNumber(item["version"]); err != nil {
		return Entry{}, fmt.Errorf("version: %w", err)
	}
	if list, ok := item["recent"].(*ddbtypes.AttributeValueMemberL); ok {
		for _, v := range list.Value {
			ms, err := parseNumber(v)
			if err != nil {
				return Entry{}, fmt.Errorf("recent: %w", err)
			}
			e.Recent = append(e.Recent, time.UnixMilli(ms))
		}
	}
	return e, nil
}

// Put は、version が読んだときのままなら書く。違えば ErrConflict。
func (s *DynamoDBStore) Put(ctx context.Context, e Entry) error {
	recent := make([]ddbtypes.AttributeValue, 0, len(e.Recent))
	for _, t := range e.Recent {
		recent = append(recent, number(t.UnixMilli()))
	}
	item := map[string]ddbtypes.AttributeValue{
		"ip":        &ddbtypes.AttributeValueMemberS{Value: e.IP},
		"recent":    &ddbtypes.AttributeValueMemberL{Value: recent},
		"count":     number(int64(len(e.Recent))),
		"denied":    &ddbtypes.AttributeValueMemberBOOL{Value: e.Denied},
		"expiresAt": number(e.ExpiresAt.Unix()),
		"version":   number(e.Version + 1),
	}
	if len(e.Recent) > 0 {
		item["lastBlockedAt"] = number(e.Recent[len(e.Recent)-1].Unix())
	}
	in := &dynamodb.PutItemInput{TableName: &s.Table, Item: item}
	if e.Version == 0 {
		in.ConditionExpression = aws.String("attribute_not_exists(ip)")
	} else {
		in.ConditionExpression = aws.String("version = :v")
		in.ExpressionAttributeValues = map[string]ddbtypes.AttributeValue{":v": number(e.Version)}
	}
	_, err := s.Client.PutItem(ctx, in)
	var failed *ddbtypes.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return ErrConflict
	}
	return err
}

// ListDenied は拒否中の記録を返す。表は小さい(ブロックされた IP だけ)ので Scan で足りる。
func (s *DynamoDBStore) ListDenied(ctx context.Context, now time.Time) ([]Entry, error) {
	var out []Entry
	pages := dynamodb.NewScanPaginator(s.Client, &dynamodb.ScanInput{
		TableName:        &s.Table,
		FilterExpression: aws.String("denied = :t AND expiresAt > :now"),
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":t":   &ddbtypes.AttributeValueMemberBOOL{Value: true},
			":now": number(now.Unix()),
		},
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			e, err := entryFromItem(item)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
	}
	return out, nil
}

// WAFAPI は、使う AWS WAF の操作。
type WAFAPI interface {
	GetIPSet(context.Context, *wafv2.GetIPSetInput, ...func(*wafv2.Options)) (*wafv2.GetIPSetOutput, error)
	UpdateIPSet(context.Context, *wafv2.UpdateIPSetInput, ...func(*wafv2.Options)) (*wafv2.UpdateIPSetOutput, error)
}

// WAFIPSet は IPSet の AWS WAF 実装(スコープは REGIONAL)。
type WAFIPSet struct {
	Client WAFAPI
	ID     string
	Name   string
}

// Get は IP セットの今の中身と LockToken を返す。
func (s *WAFIPSet) Get(ctx context.Context) ([]string, string, error) {
	out, err := s.Client.GetIPSet(ctx, &wafv2.GetIPSetInput{Id: &s.ID, Name: &s.Name, Scope: waftypes.ScopeRegional})
	if err != nil {
		return nil, "", err
	}
	return out.IPSet.Addresses, aws.ToString(out.LockToken), nil
}

// Replace は IP セットの中身をすべて置き換える。
func (s *WAFIPSet) Replace(ctx context.Context, addresses []string, lockToken string) error {
	if addresses == nil {
		// nil のままだと必須の Addresses が送られない。
		addresses = []string{}
	}
	_, err := s.Client.UpdateIPSet(ctx, &wafv2.UpdateIPSetInput{
		Id: &s.ID, Name: &s.Name, Scope: waftypes.ScopeRegional,
		Addresses: addresses, LockToken: &lockToken,
	})
	return err
}
