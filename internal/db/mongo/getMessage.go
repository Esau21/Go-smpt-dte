package db_mongo

import (
	"context"
	"errors"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func (mc *MongoClient) GetMessage(
	ctx context.Context,
	owner string,
	id string,
) (*domain.Message, error) {

	if strings.TrimSpace(owner) == "" ||
		strings.TrimSpace(id) == "" {
		return nil, ErrInvalidIdentity
	}

	var message domain.Message

	err := mc.messages.FindOne(
		ctx,
		messageFilter(owner, id),
	).Decode(&message)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	return &message, nil
}
