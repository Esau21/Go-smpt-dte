package db_mongo

import (
	"context"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (mc *MongoClient) ListMessages(
	ctx context.Context,
	owner string,
	limit int64,
	offset int64,
) ([]domain.MessageSummary, error) {

	if strings.TrimSpace(owner) == "" {
		return nil, ErrInvalidIdentity
	}

	if limit < 1 || limit > 25 || offset < 0 {
		return nil, ErrInvalidPage
	}

	filter := bson.D{
		{Key: "owner", Value: owner},
	}

	opts := options.Find().
		SetLimit(limit).
		SetSkip(offset).
		SetSort(bson.D{
			{Key: "receivedAt", Value: -1},
			{Key: "messageId", Value: -1},
		}).
		SetProjection(bson.D{
			{Key: "_id", Value: 0},
			{Key: "messageId", Value: 1},
			{Key: "threadId", Value: 1},
			{Key: "from", Value: 1},
			{Key: "subject", Value: 1},
			{Key: "date", Value: 1},
			{Key: "receivedAt", Value: 1},
		})

	cursor, err := mc.messages.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}

	defer cursor.Close(ctx)

	messages := make([]domain.MessageSummary, 0)

	if err := cursor.All(ctx, &messages); err != nil {
		return nil, err
	}

	return messages, nil
}
