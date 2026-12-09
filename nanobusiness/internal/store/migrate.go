package store

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

//go:embed migrations/*.json
var migrationsFS embed.FS

const migrationService = "nanobusiness"

type indexSpec struct {
	Name                    string  `json:"name"`
	Keys                    [][]any `json:"keys"`
	Unique                  bool    `json:"unique"`
	Sparse                  bool    `json:"sparse"`
	ExpireAfterSeconds      *int32  `json:"expireAfterSeconds"`
	PartialFilterExpression any     `json:"partialFilterExpression"`
}

type migrationSpec struct {
	Collections map[string]struct {
		Indexes []indexSpec `json:"indexes"`
	} `json:"collections"`
	// DropIndexes removes an index a later manifest replaces. MongoDB cannot
	// change an index in place, and a unique key that no longer matches the code
	// is worse than a missing one: it turns a legal second write into a conflict.
	DropIndexes map[string][]string `json:"dropIndexes"`
}

// Migrate applies every manifest once, creating collections and their indexes.
// It records each file under sys_migrations with service=nanobusiness, the same
// bookkeeping the other modules use.
func (m *MongoPort) Migrate(ctx context.Context) ([]string, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	book := m.db.Collection("sys_migrations")
	var applied []string
	for _, name := range files {
		id := migrationService + ":" + strings.TrimSuffix(name, ".json")
		if err := book.FindOne(ctx, bson.M{"_id": id}).Err(); err == nil {
			continue
		}
		raw, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return applied, err
		}
		var spec migrationSpec
		if err := json.Unmarshal(raw, &spec); err != nil {
			return applied, fmt.Errorf("%s: %w", name, err)
		}
		for coll, names := range spec.DropIndexes {
			for _, idx := range names {
				if err := m.db.Collection(coll).Indexes().DropOne(ctx, idx); err != nil {
					// IndexNotFound is the normal case on a fresh database.
					if !strings.Contains(err.Error(), "index not found") {
						return applied, fmt.Errorf("%s.%s drop %s: %w", name, coll, idx, err)
					}
				}
			}
		}
		for coll, def := range spec.Collections {
			if err := m.ensureCollection(ctx, coll); err != nil {
				return applied, err
			}
			if len(def.Indexes) == 0 {
				continue
			}
			models := make([]mongo.IndexModel, 0, len(def.Indexes))
			for _, ix := range def.Indexes {
				opts := options.Index()
				if ix.Name != "" {
					opts.SetName(ix.Name)
				}
				if ix.Unique {
					opts.SetUnique(true)
				}
				if ix.Sparse {
					opts.SetSparse(true)
				}
				if ix.ExpireAfterSeconds != nil {
					opts.SetExpireAfterSeconds(*ix.ExpireAfterSeconds)
				}
				models = append(models, mongo.IndexModel{Keys: keyDoc(ix.Keys), Options: opts})
			}
			if _, err := m.db.Collection(coll).Indexes().CreateMany(ctx, models); err != nil {
				return applied, fmt.Errorf("%s.%s: %w", name, coll, err)
			}
		}
		if _, err := book.InsertOne(ctx, bson.M{
			"_id": id, "service": migrationService, "file": name, "applied_at": time.Now().UTC(),
		}); err != nil && !mongo.IsDuplicateKeyError(err) {
			return applied, err
		}
		applied = append(applied, id)
	}
	return applied, nil
}

// Status lists the migration ids already recorded for this module.
func (m *MongoPort) Status(ctx context.Context) ([]string, error) {
	cur, err := m.db.Collection("sys_migrations").Find(ctx, bson.M{"service": migrationService})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []string
	for cur.Next(ctx) {
		var row struct {
			ID string `bson:"_id"`
		}
		if err := cur.Decode(&row); err == nil {
			out = append(out, row.ID)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ensureCollection creates a collection when it is missing; CreateCollection on
// an existing one is an error the caller does not care about.
func (m *MongoPort) ensureCollection(ctx context.Context, name string) error {
	err := m.db.CreateCollection(ctx, name)
	if err != nil && !strings.Contains(err.Error(), "already exists") {
		return fmt.Errorf("create %s: %w", name, err)
	}
	return nil
}

func keyDoc(keys [][]any) bson.D {
	doc := bson.D{}
	for _, pair := range keys {
		if len(pair) != 2 {
			continue
		}
		field, _ := pair[0].(string)
		dir, _ := pair[1].(float64)
		doc = append(doc, bson.E{Key: field, Value: int(dir)})
	}
	return doc
}
