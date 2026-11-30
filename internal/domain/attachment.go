package domain

type Attachment struct {
	Index       int    `bson:"index" json:"index"`
	Filename    string `bson:"filename" json:"filename"`
	ContentType string `bson:"contentType" json:"contentType"`
	ObjectKey   string `bson:"objectKey" json:"-"`
	Size        int64  `bson:"size" json:"size"`
}
