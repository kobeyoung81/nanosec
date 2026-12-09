package store

import (
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// EnsureDefaultAgent makes sure an account has at least one usable agent and
// returns it. Onboarding a channel identity creates the account and the
// container request but no agent; without this the account would have a running
// container and nobody to answer a message.
//
// It is idempotent: the first active agent wins, and only an account with no
// agent at all gets the deterministic "<userID>-default" row. A tombstone at
// that id is revived (the console's restore does the same), because "make sure
// the user has an agent" is an explicit instruction, not a resurrection by the
// supervisor.
func (s *Store) EnsureDefaultAgent(userID, typeID, displayName string) (string, bool, error) {
	if userID == "" {
		return "", false, fmt.Errorf("user id is required")
	}
	ctx, cancel := opCtx()
	defer cancel()

	var existing struct {
		ID string `bson:"_id"`
	}
	err := s.db.Collection(agentsCollection).FindOne(ctx,
		bson.D{
			{Key: "user_id", Value: userID},
			{Key: "status", Value: bson.D{{Key: "$ne", Value: "deleted"}}},
		},
		options.FindOne().
			SetSort(bson.D{{Key: "created_at", Value: 1}}).
			SetProjection(bson.D{{Key: "_id", Value: 1}}),
	).Decode(&existing)
	if err == nil {
		return existing.ID, false, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, fmt.Errorf("find the owner's agents: %w", err)
	}

	id := userID + "-default"
	if err := s.CreateAgent(AgentRecord{
		ID:                    id,
		UserID:                userID,
		TypeID:                typeID,
		DisplayName:           displayName,
		MaxConcurrentMessages: 4,
	}); err != nil {
		return "", false, err
	}

	// CreateAgent leaves an existing tombstone deleted (its status is $setOnInsert
	// only). Bring it back the way the console's restore does.
	if _, err := s.db.Collection(agentsCollection).UpdateOne(ctx,
		bson.D{
			{Key: "_id", Value: id},
			{Key: "status", Value: "deleted"},
		},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "status", Value: "provisioning"},
			{Key: "updated_at", Value: time.Now().UTC()},
		}}},
	); err != nil {
		return "", false, fmt.Errorf("revive the default agent: %w", err)
	}
	return id, true, nil
}

// GenesisName is what the account's built-in agent is called. It is the same for
// every account on purpose: the agent is the platform's, not the user's.
const GenesisName = "NanoSec"

// EnsureGenesisAgent makes sure the account has its built-in agent and returns
// it.
//
// The genesis agent is part of the account rather than something the user made:
// every account has exactly one, it never counts against the tier's five slots,
// and it cannot be deleted (see ErrAgentProtected). Creation is idempotent and
// safe under concurrency — the partial unique index on {user_id, kind} turns a
// second insert into a duplicate-key error, which this function reads as "the
// other caller won" instead of failing.
func (s *Store) EnsureGenesisAgent(userID string) (string, bool, error) {
	if userID == "" {
		return "", false, fmt.Errorf("user id is required")
	}
	ctx, cancel := opCtx()
	defer cancel()

	id := userID + "-nanosec"
	live := bson.D{
		{Key: "user_id", Value: userID},
		{Key: "kind", Value: GenesisKind},
		{Key: "status", Value: bson.D{{Key: "$ne", Value: "deleted"}}},
	}

	var existing struct {
		ID string `bson:"_id"`
	}
	err := s.db.Collection(agentsCollection).FindOne(ctx, live).Decode(&existing)
	if err == nil {
		return existing.ID, false, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, fmt.Errorf("find the account's genesis agent: %w", err)
	}

	err = s.CreateAgent(AgentRecord{
		ID:                    id,
		UserID:                userID,
		TypeID:                "build",
		DisplayName:           GenesisName,
		Kind:                  GenesisKind,
		MaxConcurrentMessages: 4,
	})
	if err != nil {
		// The only duplicate this insert can hit is the one the index exists for:
		// another request created the row between the lookup and now.
		if mongo.IsDuplicateKeyError(err) {
			var raced struct {
				ID string `bson:"_id"`
			}
			if findErr := s.db.Collection(agentsCollection).FindOne(ctx, live).Decode(&raced); findErr != nil {
				return "", false, fmt.Errorf("read the genesis agent created concurrently: %w", findErr)
			}
			return raced.ID, false, nil
		}
		return "", false, err
	}

	// CreateAgent leaves an existing tombstone deleted; the account's built-in
	// agent is meant to be there, so this is the explicit restore.
	if _, err := s.db.Collection(agentsCollection).UpdateOne(ctx,
		bson.D{
			{Key: "_id", Value: id},
			{Key: "status", Value: "deleted"},
		},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "status", Value: "provisioning"},
			{Key: "updated_at", Value: time.Now().UTC()},
		}}},
	); err != nil {
		return "", false, fmt.Errorf("revive the genesis agent: %w", err)
	}
	return id, true, nil
}
