package files

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// S3 is a Store in a bucket of any S3-compatible service that supports
// If-Match and If-None-Match when writing.
type S3 struct {
	client *s3.Client
	bucket string
}

// NewS3 connects to the service and creates the bucket if needed.
func NewS3(ctx context.Context, endpoint, bucket, accessKey, secretKey string) (*S3, error) {
	s := &S3{bucket: bucket, client: s3.New(s3.Options{
		BaseEndpoint: &endpoint,
		Region:       "auto",
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		// The newer checksums aren't supported everywhere.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})}
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &bucket})
	if code(err) == "NotFound" || code(err) == "NoSuchBucket" {
		_, err = s.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &bucket})
	}
	if err != nil {
		return nil, fmt.Errorf("file storage: %w", err)
	}
	return s, nil
}

func (s *S3) List(ctx context.Context, prefix string, limit int) ([]Info, error) {
	out, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: &s.bucket, Prefix: &prefix, MaxKeys: aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, err
	}
	var files []Info
	for _, o := range out.Contents {
		if !marker(o) {
			files = append(files, info(o))
		}
	}
	return files, nil
}

// marker is an object that only marks a folder, with a key that ends in /:
// it isn't a file.
func marker(o types.Object) bool { return strings.HasSuffix(aws.ToString(o.Key), "/") }

func (s *S3) Dir(ctx context.Context, dir string, limit int) (Dir, error) {
	out, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: &s.bucket, Prefix: &dir, Delimiter: aws.String("/"), MaxKeys: aws.Int32(int32(limit)),
	})
	if err != nil {
		return Dir{}, err
	}
	d := Dir{More: aws.ToBool(out.IsTruncated)}
	for _, p := range out.CommonPrefixes {
		d.Folders = append(d.Folders, aws.ToString(p.Prefix))
	}
	for _, o := range out.Contents {
		if !marker(o) {
			d.Files = append(d.Files, info(o))
		}
	}
	return d, nil
}

func info(o types.Object) Info {
	return Info{Path: aws.ToString(o.Key), Size: aws.ToInt64(o.Size), Modified: aws.ToTime(o.LastModified)}
}

func (s *S3) Get(ctx context.Context, path string) (File, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &path})
	if code(err) == "NoSuchKey" {
		return File{}, ErrNotFound
	} else if err != nil {
		return File{}, err
	}
	defer out.Body.Close()
	content, err := io.ReadAll(io.LimitReader(out.Body, MaxMedia+1))
	if err != nil {
		return File{}, err
	}
	if len(content) > MaxMedia { // a long video that arrived, or not written by Nexus
		return File{}, mistake("%s is larger than %d bytes, the most that can be read whole: ssh_upload takes it to a server, and a public link serves it", path, MaxMedia)
	}
	return File{Content: content, Version: aws.ToString(out.ETag), Author: out.Metadata["author"], Type: aws.ToString(out.ContentType)}, nil
}

func (s *S3) Open(ctx context.Context, path string) (Reader, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &path})
	if code(err) == "NoSuchKey" {
		return Reader{}, ErrNotFound
	} else if err != nil {
		return Reader{}, err
	}
	return Reader{ReadCloser: out.Body, Size: aws.ToInt64(out.ContentLength), Type: aws.ToString(out.ContentType)}, nil
}

func (s *S3) Write(ctx context.Context, path string, body io.ReadSeeker, size int64, f File) (string, error) {
	out, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &path, Body: body, ContentLength: aws.Int64(size),
		ContentType: aws.String(cmp.Or(f.Type, "text/plain; charset=utf-8")), // as Put
		Metadata:    map[string]string{"author": f.Author},
	})
	if err != nil {
		return "", err
	}
	return aws.ToString(out.ETag), nil
}

func (s *S3) Put(ctx context.Context, path string, f File) (string, error) {
	in := &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &path, Body: bytes.NewReader(f.Content),
		ContentType: aws.String(cmp.Or(f.Type, "text/plain; charset=utf-8")),
		Metadata:    map[string]string{"author": f.Author},
	}
	if f.Version == "" {
		in.IfNoneMatch = aws.String("*")
	} else {
		in.IfMatch = &f.Version
	}
	out, err := s.client.PutObject(ctx, in)
	switch code(err) {
	case "PreconditionFailed", "ConditionalRequestConflict":
		return "", ErrChanged
	case "NoSuchKey": // it had a version, but was deleted
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return aws.ToString(out.ETag), nil
}

// Delete looks for the file first: deleting one that doesn't exist isn't an
// error in S3.
func (s *S3) Delete(ctx context.Context, path string) error {
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: &path})
	switch code(err) {
	case "NotFound", "NoSuchKey":
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &path}); err != nil {
		return err
	}
	s.DropEmpty(ctx, path[:strings.LastIndex(path, "/")+1])
	return nil
}

// DropEmpty removes a folder if it is empty, and then each folder above it
// that is left empty: some stores, like SeaweedFS, keep a folder after its
// last file and list it empty. Where a store keeps none, it does nothing.
// It is tidying: what fails is left as it is.
func (s *S3) DropEmpty(ctx context.Context, dir string) {
	for ; dir != ""; dir = dir[:strings.LastIndex(strings.TrimSuffix(dir, "/"), "/")+1] {
		out, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: aws.String(dir), MaxKeys: aws.Int32(20)})
		if err != nil || slices.ContainsFunc(out.Contents, func(o types.Object) bool { return !marker(o) }) || aws.ToBool(out.IsTruncated) {
			return
		}
		if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: aws.String(dir)}); err != nil {
			return
		}
	}
}

// code returns the S3 error code of err, if it has one.
func code(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) {
		return api.ErrorCode()
	}
	return ""
}
