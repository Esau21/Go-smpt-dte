package db_mongo

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (mc *MongoClient) CreateIndexes(ctx context.Context) error {
	indexes := []struct {
		collection *mongo.Collection
		models     []mongo.IndexModel
	}{
		{
			collection: mc.messages,
			models: []mongo.IndexModel{
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "messageId", Value: 1},
					},
					Options: options.Index().
						SetUnique(true).
						SetName("owner_message_unique"),
				},
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "receivedAt", Value: -1},
						{Key: "messageId", Value: -1},
					},
					Options: options.Index().
						SetName("owner_received_at"),
				},
			},
		},
		{
			collection: mc.scanned,
			models: []mongo.IndexModel{
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "messageId", Value: 1},
					},
					Options: options.Index().
						SetUnique(true).
						SetName("owner_scanned_unique"),
				},
			},
		},
		{
			collection: mc.accounts,
			models: []mongo.IndexModel{
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
					},
					Options: options.Index().
						SetUnique(true).
						SetName("owner_account_unique"),
				},
			},
		},
		{
			collection: mc.syncJobs,
			models: []mongo.IndexModel{
				{
					Keys: bson.D{
						{Key: "jobId", Value: 1},
					},
					Options: options.Index().
						SetUnique(true).
						SetName("job_id_unique"),
				},
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "createdAt", Value: -1},
					},
					Options: options.Index().
						SetName("owner_jobs"),
				},
			},
		},
	}

	for _, item := range indexes {
		_, err := item.collection.Indexes().
			CreateMany(ctx, item.models)

		if err != nil {
			return fmt.Errorf(
				"collection %s: %w",
				item.collection.Name(),
				err,
			)
		}
	}

	return nil
}
