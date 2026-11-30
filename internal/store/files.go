package store

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type syncedAttachment struct {
	Index       int    `bson:"index"`
	Filename    string `bson:"filename"`
	ContentType string `bson:"contentType"`
	ObjectKey   string `bson:"objectKey"`
	Size        int64  `bson:"size"`
}

type syncedMessage struct {
	ID          string             `bson:"messageId"`
	From        string             `bson:"from"`
	Subject     string             `bson:"subject"`
	Attachments []syncedAttachment `bson:"attachments"`
}

// SaveFile registra un adjunto que ya fue sincronizado.
// No descarga ni vuelve a subir el contenido.
func (s *Store) SaveFile(
	ctx context.Context,
	owner string,
	messageID string,
	index int,
) (SavedFile, error) {

	var file SavedFile
	var message syncedMessage

	if owner == "" || messageID == "" || index < 0 {
		return file, errors.New("invalid file identity")
	}

	err := s.messages.FindOne(
		ctx,
		bson.M{
			"owner":     owner,
			"messageId": messageID,
		},
	).Decode(&message)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return file, ErrNotFound
	}

	if err != nil {
		return file, err
	}

	var attachment *syncedAttachment

	for i := range message.Attachments {
		if message.Attachments[i].Index == index {
			attachment = &message.Attachments[i]
			break
		}
	}

	if attachment == nil || attachment.ObjectKey == "" {
		return file, ErrNotFound
	}

	filter := bson.M{
		"owner":     owner,
		"messageId": messageID,
		"index":     index,
	}

	err = s.files.FindOne(ctx, filter).Decode(&file)

	if err == nil {
		return file, nil
	}

	if !errors.Is(err, mongo.ErrNoDocuments) {
		return file, err
	}

	id, err := s.nextID(ctx, "saved_files")

	if err != nil {
		return file, err
	}

	update := bson.M{
		"$setOnInsert": bson.M{
			"id":          id,
			"owner":       owner,
			"messageId":   messageID,
			"index":       index,
			"filename":    attachment.Filename,
			"contentType": attachment.ContentType,
			"size":        attachment.Size,
			"objectKey":   attachment.ObjectKey,
			"mailFrom":    message.From,
			"mailSubject": message.Subject,
			"createdAt":   time.Now().UTC(),
		},
	}

	err = s.files.FindOneAndUpdate(
		ctx,
		filter,
		update,
		options.FindOneAndUpdate().
			SetUpsert(true).
			SetReturnDocument(options.After),
	).Decode(&file)

	if mongo.IsDuplicateKeyError(err) {
		err = s.files.FindOne(
			ctx,
			filter,
		).Decode(&file)
	}

	return file, err
}

func (s *Store) ListFiles(
	ctx context.Context,
	owner string,
	messageID string,
) ([]SavedFile, error) {

	if owner == "" {
		return nil, errors.New("owner is required")
	}

	filter := bson.M{
		"owner": owner,
	}

	if messageID != "" {
		filter["messageId"] = messageID
	}

	opts := options.Find().SetSort(bson.D{
		{Key: "createdAt", Value: -1},
		{Key: "id", Value: -1},
	})

	cursor, err := s.files.Find(
		ctx,
		filter,
		opts,
	)

	if err != nil {
		return nil, err
	}

	defer cursor.Close(ctx)

	files := make([]SavedFile, 0)

	if err := cursor.All(ctx, &files); err != nil {
		return nil, err
	}

	return files, nil
}

func (s *Store) GetFile(
	ctx context.Context,
	owner string,
	id int64,
) (SavedFile, error) {

	var file SavedFile

	if owner == "" || id <= 0 {
		return file, ErrNotFound
	}

	err := s.files.FindOne(
		ctx,
		bson.M{
			"owner": owner,
			"id":    id,
		},
	).Decode(&file)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return file, ErrNotFound
	}

	return file, err
}

func (s *Store) DeleteFile(
	ctx context.Context,
	owner string,
	id int64,
) error {

	if owner == "" || id <= 0 {
		return ErrNotFound
	}

	result, err := s.files.DeleteOne(
		ctx,
		bson.M{
			"owner": owner,
			"id":    id,
		},
	)

	if err != nil {
		return err
	}

	if result.DeletedCount == 0 {
		return ErrNotFound
	}

	return nil
}
