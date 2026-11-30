package db

import (
	"context"
	"errors"

	db_mongo "github.com/Esau21/Go-smpt-dte/internal/db/mongo"
	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type IDatabase interface {
	Close(ctx context.Context) error
	CountMessages(ctx context.Context, owner string) (int64, error)
	GetMessage(ctx context.Context, owner string, id string) (*domain.Message, error)
	CreateIndexes(ctx context.Context) error
	KnownMessages(ctx context.Context, owner string, ids []string) (map[string]bool, error)
	ListMessages(ctx context.Context, owner string, limit int64, offset int64) ([]domain.MessageSummary, error)
	MarkScanned(ctx context.Context, owner string, messageID string, status domain.ScanStatus) error
	Ping(ctx context.Context) error
	UpsertMessage(ctx context.Context, message domain.Message) (bool, error)
	MongoDatabase() *mongo.Database
}

var NewDatabase = func(ctx context.Context) (IDatabase, error) {
	dbType, err := validations.RequiredEnv("DB_CONTEXT")
	if err != nil {
		return nil, err
	}

	switch dbType {
	case "mongo":
		return db_mongo.SetupMongo(ctx)
	default:
		return nil, errors.New("unsupported database backend")
	}
}
