package domain

import (
	"time"
)

type Message struct {
	Owner    string `bson:"owner" json:"'-',omitempty"`
	ID       string `bson:"messageId" json:"id"`
	ThreadID string `bson:"threadId" json:"threadId"`
	Provider string `bson:"provider" json:"provider"`

	From    string `bson:"from" json:"from"`
	To      string `bson:"to" json:"to"`
	Subject string `bson:"subject" json:"subject"`
	Date    string `bson:"date" json:"date"`
	Text    string `bson:"text" json:"text"`
	HTML    string `bson:"html" json:"html"`

	CodigoGeneracion string `bson:"codigoGeneracion" json:"codigoGeneracion"`
	DTE              []byte `bson:"dte" json:"'dte',omitempty"`
	DTEIndex         int    `bson:"dteIndex" json:"'dteIndex',omitempty"`
	DTEObjectKey     string `bson:"dteObjectKey" json:"'dteObjectKey',omitempty"`

	Attachments []Attachment       `bson:"attachments" json:"attachments"`
	Inlines     []InlineAttachment `bson:"inlines" json:"-"`

	ReceivedAt time.Time `bson:"receivedAt" json:"receivedAt"`
	SyncedAt   time.Time `bson:"syncedAt" json:"syncedAt,omitempty"`
}

func (m *Message) HasDTE() bool {
	return m != nil &&
		m.CodigoGeneracion != "" &&
		len(m.DTE) > 0
}
