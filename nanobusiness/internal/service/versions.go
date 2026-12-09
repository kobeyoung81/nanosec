package service

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// VersionRow is one row of the definition page's 版本 tab. The spec itself is not
// sent: the tab lists versions, it does not render them.
type VersionRow struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Version     string `json:"version"`
	Checksum    string `json:"checksum"`
	PublishedBy string `json:"published_by"`
	CreatedAt   any    `json:"created_at"`
}

// Versions lists a unit's immutable versions, newest first.
func (s *Service) Versions(ctx context.Context, orgID, buID string) ([]VersionRow, error) {
	if _, err := s.Get(ctx, orgID, buID); err != nil {
		return nil, err
	}
	cur, err := s.DB.Collection("bu_versions").Find(ctx, bson.M{"org_id": orgID, "bu_id": buID},
		options.Find().SetSort(bson.M{"number": -1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []VersionRow{}
	for cur.Next(ctx) {
		var v Version
		if err := cur.Decode(&v); err != nil {
			continue
		}
		out = append(out, VersionRow{
			ID: v.ID, Number: v.Number, Version: v.Version, Checksum: v.Checksum,
			PublishedBy: v.PublishedBy, CreatedAt: v.CreatedAt,
		})
	}
	return out, nil
}

// DiffView is the upgrade panel's payload: the two versions compared and the
// three groups spec.Compare produces.
type DiffView struct {
	From    int       `json:"from"`
	To      int       `json:"to"`
	Diff    spec.Diff `json:"diff"`
	Running int       `json:"running_instances"`
	Note    string    `json:"note,omitempty"`
}

// Diff compares two versions of one unit. Without numbers it compares the last
// two, which is what "升级" asks.
func (s *Service) Diff(ctx context.Context, orgID, buID string, a, b int) (*DiffView, error) {
	rows, err := s.versionsWithSpec(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	if len(rows) == 1 {
		// One version is not an error: the panel says "no comparison yet".
		return &DiffView{From: rows[0].Number, To: rows[0].Number, Diff: spec.Diff{Added: []string{}, Removed: []string{}, Changed: []spec.Change{}},
			Note: "只有一个版本，暂时没有可对比的上一版"}, nil
	}
	pick := func(n int) *Version {
		for i := range rows {
			if rows[i].Number == n {
				return &rows[i]
			}
		}
		return nil
	}
	to := rows[0]
	from := rows[1]
	if a > 0 && b > 0 {
		if p, q := pick(a), pick(b); p != nil && q != nil {
			from, to = *p, *q
		}
	}
	oldDoc, err := spec.Decode(from.Spec)
	if err != nil {
		return nil, err
	}
	newDoc, err := spec.Decode(to.Spec)
	if err != nil {
		return nil, err
	}
	running, _ := s.DB.Collection("bu_workflows").CountDocuments(ctx,
		bson.M{"org_id": orgID, "bu_id": buID, "state": "running"})
	out := &DiffView{
		From: from.Number, To: to.Number,
		Diff:    spec.Compare(oldDoc.BusinessUnit, newDoc.BusinessUnit),
		Running: int(running),
	}
	if running > 0 {
		out.Note = "在跑的实例钉在各自启动时的版本上跑完；新实例用新版本。"
	}
	return out, nil
}

func (s *Service) versionsWithSpec(ctx context.Context, orgID, buID string) ([]Version, error) {
	cur, err := s.DB.Collection("bu_versions").Find(ctx, bson.M{"org_id": orgID, "bu_id": buID},
		options.Find().SetSort(bson.M{"number": -1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []Version
	for cur.Next(ctx) {
		var v Version
		if err := cur.Decode(&v); err == nil {
			out = append(out, v)
		}
	}
	if errors.Is(cur.Err(), mongo.ErrNoDocuments) {
		return out, nil
	}
	return out, cur.Err()
}
