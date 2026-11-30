package db_mongo

import (
	"context"
	"strings"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (mc *MongoClient) MarkScanned(
	ctx context.Context,
	owner string,
	messageID string,
	status domain.ScanStatus,
) error {

	if strings.TrimSpace(owner) == "" ||
		strings.TrimSpace(messageID) == "" {
		return ErrInvalidIdentity
	}

	if status != domain.ScanImported && status != domain.ScanNoDTE {
		return ErrInvalidScanStatus
	}

	filter := messageFilter(owner, messageID)

	update := bson.D{
		{
			Key: "$set",
			Value: bson.D{
				{Key: "status", Value: status},
				{Key: "scannedAt", Value: time.Now().UTC()},
			},
		},
	}

	_, err := mc.scanned.UpdateOne(
		ctx,
		filter,
		update,
		options.UpdateOne().SetUpsert(true),
	)

	if mongo.IsDuplicateKeyError(err) {
		_, err = mc.scanned.UpdateOne(ctx, filter, update)
	}

	return err
}
