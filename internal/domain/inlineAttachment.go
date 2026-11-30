package domain

type InlineAttachment struct {
	ContentID   string `bson:"contentId"`
	ContentType string `bson:"contentType"`
	ObjectKey   string `bson:"objectKey"`
}
