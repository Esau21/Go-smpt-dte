package db_mongo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

func disconnect(client *mongo.Client) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	_ = client.Disconnect(ctx)
}
