package domain

import "time"

type MessageSummary struct {
	ID         string    `bson:"messageId" json:"id"`
	ThreadID   string    `bson:"threadId" json:"threadId"`
	From       string    `bson:"from" json:"from"`
	Subject    string    `bson:"subject" json:"subject"`
	Date       string    `bson:"date" json:"date"`
	ReceivedAt time.Time `bson:"receivedAt" json:"receivedAt"`
}
