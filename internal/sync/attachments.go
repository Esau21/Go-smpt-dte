package sync

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
)

func hashKey(value string) string {
	return fmt.Sprintf(
		"%x",
		sha256.Sum256([]byte(value)),
	)
}

func messagePrefix(owner, messageID string) string {
	return fmt.Sprintf(
		"mail-sync/%s/%s",
		hashKey(owner),
		hashKey(messageID),
	)
}

func contentTypeOf(
	contentType string,
	content []byte,
) string {

	if contentType != "" {
		return contentType
	}

	return http.DetectContentType(content)
}

func (s *Service) uploadAttachments(
	ctx context.Context,
	owner string,
	message *domain.Message,
) ([]domain.Attachment, string, error) {

	prefix := messagePrefix(owner, message.ID)

	attachments := make(
		[]domain.Attachment,
		0,
		len(message.Attachments),
	)

	var dteObjectKey string

	for _, attachment := range message.Attachments {

		key := prefix +
			"/attachments/" +
			strconv.Itoa(attachment.Index)

		contentType := contentTypeOf(
			attachment.ContentType,
			attachment.Content,
		)

		err := s.objects.Put(
			ctx,
			key,
			attachment.Content,
			contentType,
		)

		if err != nil {
			return nil, "", fmt.Errorf(
				"upload attachment %d: %w",
				attachment.Index,
				err,
			)
		}

		attachments = append(
			attachments,
			domain.Attachment{
				Index:       attachment.Index,
				Filename:    attachment.Filename,
				ContentType: contentType,
				ObjectKey:   key,
				Size: int64(
					len(attachment.Content),
				),
			},
		)

		if attachment.Index == message.DTEIndex {
			dteObjectKey = key
		}
	}

	return attachments, dteObjectKey, nil
}

func (s *Service) uploadInlines(
	ctx context.Context,
	owner string,
	message *domain.Message,
) ([]domain.InlineAttachment, error) {

	prefix := messagePrefix(owner, message.ID)

	inlines := make(
		[]domain.InlineAttachment,
		0,
		len(message.Inlines),
	)

	for _, inline := range message.Inlines {

		key := prefix +
			"/inlines/" +
			hashKey(inline.ContentID)

		contentType := contentTypeOf(
			inline.ContentType,
			inline.Content,
		)

		err := s.objects.Put(
			ctx,
			key,
			inline.Content,
			contentType,
		)

		if err != nil {
			return nil, fmt.Errorf(
				"upload inline attachment: %w",
				err,
			)
		}

		inlines = append(
			inlines,
			domain.InlineAttachment{
				ContentID:   inline.ContentID,
				ContentType: contentType,
				ObjectKey:   key,
			},
		)
	}

	return inlines, nil
}
