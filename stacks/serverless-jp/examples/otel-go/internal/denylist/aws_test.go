package denylist

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

// fakeDynamoDB は、1 件だけを持つ DynamoDBAPI のテスト用の実装。
type fakeDynamoDB struct {
	item    map[string]ddbtypes.AttributeValue
	lastPut *dynamodb.PutItemInput
	putErr  error
}

func (f *fakeDynamoDB) GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return &dynamodb.GetItemOutput{Item: f.item}, nil
}

func (f *fakeDynamoDB) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	f.lastPut = in
	if f.putErr != nil {
		return nil, f.putErr
	}
	f.item = in.Item
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeDynamoDB) Scan(context.Context, *dynamodb.ScanInput, ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	return &dynamodb.ScanOutput{Items: []map[string]ddbtypes.AttributeValue{f.item}}, nil
}

func TestDynamoDBStoreRoundTrip(t *testing.T) {
	// Arrange
	client := &fakeDynamoDB{}
	store := &DynamoDBStore{Client: client, Table: "waf-deny"}
	ctx := context.Background()

	// Act: 新規は「まだない」こと、更新は version が同じことを条件に書く。
	first, err := store.Get(ctx, "203.0.113.1")
	if err != nil {
		t.Fatal(err)
	}
	first.Recent, first.Denied, first.ExpiresAt = ago(time.Minute, 0), true, now.Add(time.Hour)
	if err := store.Put(ctx, first); err != nil {
		t.Fatal(err)
	}
	insertCondition := aws.ToString(client.lastPut.ConditionExpression)
	second, err := store.Get(ctx, "203.0.113.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, second); err != nil {
		t.Fatal(err)
	}
	listed, err := store.ListDenied(ctx, now)

	// Assert
	if err != nil || len(listed) != 1 || listed[0].Version != 2 {
		t.Fatalf("保存した記録が一覧に出るはず: %+v %v", listed, err)
	}
	if insertCondition != "attribute_not_exists(ip)" || aws.ToString(client.lastPut.ConditionExpression) != "version = :v" {
		t.Fatalf("条件付きで書くはず: %q %q", insertCondition, aws.ToString(client.lastPut.ConditionExpression))
	}
	if second.Version != 1 || !second.Denied || !second.ExpiresAt.Equal(first.ExpiresAt) || !slices.EqualFunc(second.Recent, first.Recent, time.Time.Equal) {
		t.Fatalf("書いた値がそのまま読めるはず: %+v", second)
	}
}

func TestDynamoDBStorePutConflict(t *testing.T) {
	// Arrange
	store := &DynamoDBStore{Client: &fakeDynamoDB{putErr: &ddbtypes.ConditionalCheckFailedException{}}, Table: "waf-deny"}

	// Act
	err := store.Put(context.Background(), Entry{IP: "203.0.113.1"})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ErrConflict のはず: %v", err)
	}
}

func TestEntryFromItemRejectsBrokenItem(t *testing.T) {
	ip := &ddbtypes.AttributeValueMemberS{Value: "203.0.113.1"}
	for name, item := range map[string]map[string]ddbtypes.AttributeValue{
		"ip がない":        {},
		"expiresAt がない": {"ip": ip},
		"version がない":   {"ip": ip, "expiresAt": number(1)},
	} {
		// Act
		_, err := entryFromItem(item)

		// Assert
		if err == nil {
			t.Errorf("%s ならエラーのはず", name)
		}
	}
}

// fakeWAF は WAFAPI のテスト用の実装。
type fakeWAF struct {
	updated *wafv2.UpdateIPSetInput
}

func (f *fakeWAF) GetIPSet(context.Context, *wafv2.GetIPSetInput, ...func(*wafv2.Options)) (*wafv2.GetIPSetOutput, error) {
	return &wafv2.GetIPSetOutput{IPSet: &waftypes.IPSet{Addresses: []string{"203.0.113.1/32"}}, LockToken: aws.String("lock")}, nil
}

func (f *fakeWAF) UpdateIPSet(_ context.Context, in *wafv2.UpdateIPSetInput, _ ...func(*wafv2.Options)) (*wafv2.UpdateIPSetOutput, error) {
	f.updated = in
	return &wafv2.UpdateIPSetOutput{}, nil
}

func TestWAFIPSetReplacesWithLockToken(t *testing.T) {
	// Arrange
	client := &fakeWAF{}
	set := &WAFIPSet{Client: client, ID: "id", Name: "deny"}

	// Act
	addresses, token, err := set.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = set.Replace(context.Background(), nil, token)

	// Assert
	if err != nil || len(addresses) != 1 {
		t.Fatalf("読み書きできるはず: %v %v", addresses, err)
	}
	in := client.updated
	if in.Addresses == nil || aws.ToString(in.LockToken) != "lock" || in.Scope != waftypes.ScopeRegional {
		t.Fatalf("空でも nil でないアドレスと LockToken を渡すはず: %+v", in)
	}
}
