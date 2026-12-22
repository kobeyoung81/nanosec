package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// BlobTTL is how long an uploaded body stays readable. Long enough that a
// retried asset_put still works, short enough that a forgotten upload does not
// grow the database forever; the TTL index in migration 009 enforces it.
const BlobTTL = 24 * time.Hour

// MaxBlobBytes is the ceiling for one uploaded delivery. It matches the inline
// ceiling an asset revision already has, so the two paths accept the same sizes.
const MaxBlobBytes = 256 << 10

// PutBlob stores one uploaded body and returns its handle. The handle is the
// content hash, so the same document uploaded twice costs one row.
func (s *Service) PutBlob(ctx context.Context, content []byte, media string) (string, error) {
	if len(content) == 0 {
		return "", fmt.Errorf("%w: the uploaded file is empty", ErrBadBody)
	}
	if len(content) > MaxBlobBytes {
		return "", fmt.Errorf("%w: body must be at most %d bytes", ErrContentTooLarge, MaxBlobBytes)
	}
	sum := sha256.Sum256(content)
	id := hex.EncodeToString(sum[:])
	if _, err := s.DB.Collection("bu_blobs").UpdateOne(ctx,
		bson.M{"_id": id},
		bson.M{"$set": bson.M{
			"content": content, "media_type": media, "size": len(content),
			"expires_at": s.Now().Add(BlobTTL),
		}},
		options.UpdateOne().SetUpsert(true)); err != nil {
		return "", err
	}
	return id, nil
}

// GetBlob reads one uploaded body. An expired or unknown handle is ErrNotFound,
// which the tool layer renders as a normal "not found" so a caller can retry the
// upload.
func (s *Service) GetBlob(ctx context.Context, id string) ([]byte, string, error) {
	var row struct {
		Content []byte `bson:"content"`
		Media   string `bson:"media_type"`
	}
	if err := s.DB.Collection("bu_blobs").FindOne(ctx, bson.M{"_id": id}).Decode(&row); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, "", fmt.Errorf("%w: blob %s", ErrNotFound, id)
		}
		return nil, "", err
	}
	return row.Content, row.Media, nil
}

// PutAssetBlob records a delivery whose bytes came through /mcp/blobs. It exists
// so the inline path (a short text) and the uploaded path (a long document) do
// not have to share one request shape.
func (s *Service) PutAssetBlob(ctx context.Context, orgID, taskID, asset, blobID, media, actor string) (map[string]any, error) {
	content, blobMedia, err := s.GetBlob(ctx, blobID)
	if err != nil {
		return nil, err
	}
	blobMedia = normalizeUploadType(blobMedia)
	if media != "" {
		normalized, merr := spec.NormalizeMediaType(media)
		if merr != nil {
			return nil, fmt.Errorf("%w: %s", ErrBadBody, merr)
		}
		media = normalized
	}
	if media == "" {
		media = blobMedia
	} else if blobMedia != "" && blobMedia != media {
		return nil, fmt.Errorf("%w: media_type %q does not match the uploaded file type %q", ErrBadBody, media, blobMedia)
	}
	return s.PutAsset(ctx, orgID, taskID, asset, string(content), nil, media, actor)
}

// normalizeUploadType cleans the Content-Type an upload carried. An unknown or
// generic type is "no type" so an explicit media_type can still name it.
func normalizeUploadType(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.IndexByte(v, ';'); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	if v == "" {
		return ""
	}
	normalized, err := spec.NormalizeMediaType(v)
	if err != nil {
		return ""
	}
	if normalized == "application/octet-stream" {
		return ""
	}
	return normalized
}
