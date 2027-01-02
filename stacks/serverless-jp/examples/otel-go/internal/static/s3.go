package static

import (
	"context"
	"errors"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3Store は Store の S3 実装。
type S3Store struct {
	client *s3.Client
	bucket string
}

// NewS3Store は S3Store を作る。
func NewS3Store(client *s3.Client, bucket string) *S3Store {
	return &S3Store{client: client, bucket: bucket}
}

// Get は S3 からファイルを読む。上限を 1 バイト超えたところで読むのをやめる。
func (s *S3Store) Get(ctx context.Context, key string) (Object, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	var noKey *types.NoSuchKey
	if errors.As(err, &noKey) {
		return Object{}, ErrNotFound
	}
	if err != nil {
		return Object{}, err
	}
	defer func() { _ = out.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(out.Body, maxBytes+1))
	if err != nil {
		return Object{}, err
	}
	return Object{Body: body, ETag: aws.ToString(out.ETag)}, nil
}
