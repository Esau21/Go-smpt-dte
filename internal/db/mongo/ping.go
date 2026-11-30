package db_mongo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func (mc *MongoClient) Ping(ctx context.Context) error {
	return mc.client.Ping(ctx, readpref.Primary())
}
