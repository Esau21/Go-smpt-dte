package db_mongo

import "go.mongodb.org/mongo-driver/v2/bson"

func messageFilter(owner, id string) bson.D {
	return bson.D{
		{Key: "owner", Value: owner},
		{Key: "messageId", Value: id},
	}
}
