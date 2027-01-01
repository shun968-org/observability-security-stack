package main

import (
	"context"
	"encoding/base64"
	"io"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestNewHTTPRequestConvertsEvent(t *testing.T) {
	// Arrange
	event := events.LambdaFunctionURLRequest{
		RawPath:        "/api/orders",
		RawQueryString: "limit=10",
		Headers: map[string]string{
			"content-type":     "application/json",
			"x-user-email":     "operator@example.com",
			"x-amz-content-sha256": "abc",
		},
		Body: `{"item":"りんご"}`,
		RequestContext: events.LambdaFunctionURLRequestContext{
			DomainName: "abc.lambda-url.ap-northeast-1.on.aws",
			HTTP: events.LambdaFunctionURLRequestContextHTTPDescription{
				Method:   "POST",
				SourceIP: "203.0.113.1",
			},
		},
	}

	// Act
	req, err := newHTTPRequest(context.Background(), event)

	// Assert
	if err != nil {
		t.Fatalf("変換できるはず: %v", err)
	}
	if req.Method != "POST" {
		t.Fatalf("メソッドが違う: %s", req.Method)
	}
	if req.URL.Path != "/api/orders" || req.URL.RawQuery != "limit=10" {
		t.Fatalf("パスとクエリが違う: %s?%s", req.URL.Path, req.URL.RawQuery)
	}
	if req.Host != "abc.lambda-url.ap-northeast-1.on.aws" {
		t.Fatalf("ホストが違う: %s", req.Host)
	}
	if req.Header.Get("x-user-email") != "operator@example.com" {
		t.Fatalf("ヘッダが引き継がれるはず: %v", req.Header)
	}
	body, _ := io.ReadAll(req.Body)
	if string(body) != `{"item":"りんご"}` {
		t.Fatalf("本文が違う: %s", body)
	}
}

func TestNewHTTPRequestDecodesBase64Body(t *testing.T) {
	// Arrange
	raw := []byte(`{"item":"みかん"}`)
	event := events.LambdaFunctionURLRequest{
		RawPath:         "/api/orders",
		Body:            base64.StdEncoding.EncodeToString(raw),
		IsBase64Encoded: true,
		RequestContext: events.LambdaFunctionURLRequestContext{
			HTTP: events.LambdaFunctionURLRequestContextHTTPDescription{Method: "POST"},
		},
	}

	// Act
	req, err := newHTTPRequest(context.Background(), event)

	// Assert
	if err != nil {
		t.Fatalf("変換できるはず: %v", err)
	}
	body, _ := io.ReadAll(req.Body)
	if string(body) != string(raw) {
		t.Fatalf("base64 を復号した本文が違う: %s", body)
	}
}
