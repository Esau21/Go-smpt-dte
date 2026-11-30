package db_mongo

import (
	"context"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func (mc *MongoClient) CountMessages(
	ctx context.Context,
	owner string,
) (int64, error) {

	if strings.TrimSpace(owner) == "" {
		return 0, ErrInvalidIdentity
	}

	return mc.messages.CountDocuments(
		ctx,
		bson.D{{Key: "owner", Value: owner}},
	)
}
