package domain

type Attachment struct {
	Index       int    `bson:"index" json:"index"`
	Filename    string `bson:"filename" json:"filename"`
	ContentType string `bson:"contentType" json:"contentType"`
	ObjectKey   string `bson:"objectKey" json:"'-',omitempty"`
	Size        int64  `bson:"size" json:"size"`
	Content     []byte `bson:"content" json:"content,omitempty"`
}
