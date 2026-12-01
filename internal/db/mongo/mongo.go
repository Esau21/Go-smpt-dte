package db_mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var (
	ErrNotFound          = errors.New("message not found")
	ErrInvalidIdentity   = errors.New("owner and message id are required")
	ErrInvalidPage       = errors.New("invalid pagination")
	ErrInvalidScanStatus = errors.New("invalid scan status")
)

type MongoClient struct {
	client   *mongo.Client
	database *mongo.Database
	messages *mongo.Collection
	scanned  *mongo.Collection
	accounts *mongo.Collection
	syncJobs *mongo.Collection
}

var SetupMongo = func(ctx context.Context) (*MongoClient, error) {
	uri, err := validations.RequiredEnv("MONGODB_URI")
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	opts := options.Client().
		ApplyURI(uri).
		SetConnectTimeout(10 * time.Second).
		SetServerSelectionTimeout(10 * time.Second).
		SetMaxPoolSize(10).
		SetMinPoolSize(0)

	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("mongodb connect: %w", err)
	}

	name, err := validations.RequiredEnv("DB_NAME")
	if err != nil {
		return nil, err
	}

	database := client.Database(name)

	data := &MongoClient{
		client:   client,
		database: database,
		messages: database.Collection("messages"),
		scanned:  database.Collection("scanned_messages"),
		accounts: database.Collection("mail_accounts"),
		syncJobs: database.Collection("sync_jobs"),
	}

	if err := data.CreateIndexes(ctx); err != nil {
		disconnect(client)
		return nil, fmt.Errorf("mongodb indexes: %w", err)
	}

	return data, nil
}
