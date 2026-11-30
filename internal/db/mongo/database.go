package db_mongo

import "go.mongodb.org/mongo-driver/v2/mongo"

func (mc *MongoClient) MongoDatabase() *mongo.Database {
	return mc.database
}
