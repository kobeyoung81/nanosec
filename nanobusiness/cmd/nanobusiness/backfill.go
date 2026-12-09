package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// backfillSpecs turns every existing unit into a definition plus a unit that
// follows it. Before this change a unit's id doubled as the definition id, so
// spec_id = unit id preserves the lineage exactly and changes nothing a reader
// can observe. The command is idempotent: a second run creates nothing.
func backfillSpecs(args []string) int {
	dry := false
	for _, a := range args {
		if a == "--dry-run" {
			dry = true
		}
	}
	cfg := config.Load()
	if cfg.MongoURI == "" {
		fmt.Fprintln(os.Stderr, "NANOSEC_BUSINESS_MONGO_URI is not set")
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	mp, err := store.OpenMongo(ctx, cfg.MongoURI, store.DatabaseName(cfg.MongoURI))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	defer mp.Close(ctx)
	db := mp.DB()

	var units []struct {
		OrgID      string     `bson:"org_id"`
		ID         string     `bson:"id"`
		Name       string     `bson:"name"`
		SpecID     string     `bson:"spec_id"`
		SpecNumber int        `bson:"spec_number"`
		CreatedBy  string     `bson:"created_by"`
		CreatedAt  time.Time  `bson:"created_at"`
		DeletedAt  *time.Time `bson:"deleted_at"`
	}
	cur, err := db.Collection("bu_business_units").Find(ctx, bson.M{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	if err := cur.All(ctx, &units); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}

	createdSpecs, createdVersions, skipped := 0, 0, 0
	seq := 0
	for _, u := range units {
		// A soft-deleted unit is invisible; giving it a definition would only
		// fill the library with rows nobody can open.
		if u.DeletedAt != nil {
			skipped++
			continue
		}
		// A unit that already carries a definition is done; re-running must not
		// touch it, or the ids would grow on every deploy.
		if u.SpecID != "" && u.SpecID != u.ID {
			skipped++
			continue
		}
		type versionRow struct {
			Number   int             `bson:"number"`
			Version  string          `bson:"version"`
			Spec     json.RawMessage `bson:"spec"`
			Checksum string          `bson:"checksum"`
			ReportID string          `bson:"report_id"`
		}
		var versions []versionRow
		vcur, err := db.Collection("bu_versions").Find(ctx,
			bson.M{"org_id": u.OrgID, "bu_id": u.ID},
			options.Find().SetSort(bson.M{"number": 1}))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return exitFailure
		}
		if err := vcur.All(ctx, &versions); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return exitFailure
		}
		if len(versions) == 0 {
			// Never activated: the working copy is the only definition we have.
			var draft struct {
				Spec     json.RawMessage `bson:"spec"`
				ReportID string          `bson:"report_id"`
				Source   struct {
					Checksum string `bson:"checksum"`
				} `bson:"source"`
			}
			if err := db.Collection("bu_import_drafts").FindOne(ctx,
				bson.M{"org_id": u.OrgID, "bu_id": u.ID}).Decode(&draft); err != nil {
				if errors.Is(err, mongo.ErrNoDocuments) {
					skipped++
					continue
				}
				fmt.Fprintln(os.Stderr, err)
				return exitFailure
			}
			versions = []versionRow{{Number: 1, Spec: draft.Spec, Checksum: draft.Source.Checksum, ReportID: draft.ReportID}}
		}

		latest := 0
		for _, v := range versions {
			// Track the newest number before the upsert: on a second run every
			// version already exists and the loop continues early, which used to
			// leave latest at 0 and reset spec_number on healthy units.
			if v.Number > latest {
				latest = v.Number
			}
			seq++
			doc := bson.M{
				"_id":    fmt.Sprintf("spv_%d_%d", time.Now().UnixNano(), seq),
				"org_id": u.OrgID, "spec_id": u.ID, "number": v.Number,
				"version": v.Version, "name": u.Name, "spec": v.Spec,
				"checksum": v.Checksum, "report_id": v.ReportID,
				"created_by": "backfill", "created_at": time.Now().UTC(),
			}
			if !dry {
				res, err := db.Collection("bu_spec_versions").UpdateOne(ctx,
					bson.M{"org_id": u.OrgID, "spec_id": u.ID, "number": v.Number},
					bson.M{"$setOnInsert": doc}, options.UpdateOne().SetUpsert(true))
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					return exitFailure
				}
				if res.UpsertedID == nil {
					continue // already there, this run created nothing
				}
			}
			createdVersions++
		}
		if !dry {
			res, err := db.Collection("bu_specs").UpdateOne(ctx,
				bson.M{"org_id": u.OrgID, "id": u.ID},
				bson.M{
					"$setOnInsert": bson.M{
						"org_id": u.OrgID, "id": u.ID, "name": u.Name,
						"created_by": "backfill", "created_at": time.Now().UTC(),
					},
					"$set": bson.M{"updated_at": time.Now().UTC()},
					"$max": bson.M{"latest": latest},
				}, options.UpdateOne().SetUpsert(true))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return exitFailure
			}
			if res.UpsertedID != nil {
				createdSpecs++
			}
			if _, err := db.Collection("bu_business_units").UpdateOne(ctx,
				bson.M{"org_id": u.OrgID, "id": u.ID},
				bson.M{"$set": bson.M{"spec_id": u.ID, "spec_number": latest}}); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return exitFailure
			}
		} else {
			createdVersions += 0
			createdSpecs++
		}
	}
	out, _ := json.Marshal(map[string]any{
		"units": len(units), "specs_created": createdSpecs,
		"versions_created": createdVersions, "skipped": skipped, "dry_run": dry,
	})
	fmt.Println(string(out))
	return exitOK
}
