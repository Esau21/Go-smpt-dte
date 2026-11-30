package db_mongo

import (
	"context"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (mc *MongoClient) KnownMessages(
	ctx context.Context,
	owner string,
	ids []string,
) (map[string]bool, error) {

	if strings.TrimSpace(owner) == "" {
		return nil, ErrInvalidIdentity
	}

	known := make(map[string]bool, len(ids))

	if len(ids) == 0 {
		return known, nil
	}

	filter := bson.D{
		{Key: "owner", Value: owner},
		{
			Key: "messageId",
			Value: bson.D{
				{Key: "$in", Value: ids},
			},
		},
	}

	opts := options.Find().
		SetProjection(bson.D{
			{Key: "_id", Value: 0},
			{Key: "messageId", Value: 1},
		})

	cursor, err := mc.scanned.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}

	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var message domain.ScannedMessage

		if err := cursor.Decode(&message); err != nil {
			return nil, err
		}

		known[message.MessageID] = true
	}

	if err := cursor.Err(); err != nil {
		return nil, err
	}

	return known, nil
}
