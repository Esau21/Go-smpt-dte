package db_mongo

import (
	"context"
	"strings"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (mc *MongoClient) UpsertMessage(
	ctx context.Context,
	message domain.Message,
) (bool, error) {

	if strings.TrimSpace(message.Owner) == "" ||
		strings.TrimSpace(message.ID) == "" {
		return false, ErrInvalidIdentity
	}

	message.SyncedAt = time.Now().UTC()

	if message.Attachments == nil {
		message.Attachments = []domain.Attachment{}
	}

	result, err := mc.messages.ReplaceOne(
		ctx,
		messageFilter(message.Owner, message.ID),
		message,
		options.Replace().SetUpsert(true),
	)

	if mongo.IsDuplicateKeyError(err) {
		result, err = mc.messages.ReplaceOne(
			ctx,
			messageFilter(message.Owner, message.ID),
			message,
		)
	}

	if err != nil {
		return false, err
	}

	return result.UpsertedCount > 0, nil
}
