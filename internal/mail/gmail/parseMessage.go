package mail_gmail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/dte"
	"github.com/jhillyerd/enmime/v2"
	"google.golang.org/api/gmail/v1"
)

func parseMessage(
	message *gmail.Message,
) (*domain.Message, error) {

	if message == nil || message.Raw == "" {
		return nil, errors.New("empty raw message")
	}

	raw, err := base64.RawURLEncoding.DecodeString(
		strings.TrimRight(message.Raw, "="),
	)

	if err != nil {
		return nil, fmt.Errorf("decode message: %w", err)
	}

	envelope, err := enmime.ReadEnvelope(
		bytes.NewReader(raw),
	)

	if err != nil {
		return nil, fmt.Errorf("parse message: %w", err)
	}

	result := &domain.Message{
		ID:          message.Id,
		ThreadID:    message.ThreadId,
		Provider:    "gmail",
		From:        envelope.GetHeader("From"),
		To:          envelope.GetHeader("To"),
		Subject:     envelope.GetHeader("Subject"),
		Date:        envelope.GetHeader("Date"),
		Text:        envelope.Text,
		HTML:        envelope.HTML,
		ReceivedAt:  receivedAt(message, envelope),
		DTEIndex:    -1,
		Attachments: extractAttachments(envelope),
		Inlines:     extractInlines(envelope),
	}

	extractDTE(result)

	return result, nil
}

func receivedAt(
	message *gmail.Message,
	envelope *enmime.Envelope,
) time.Time {

	if message.InternalDate > 0 {
		return time.UnixMilli(
			message.InternalDate,
		).UTC()
	}

	date, err := mail.ParseDate(
		envelope.GetHeader("Date"),
	)

	if err != nil {
		return time.Time{}
	}

	return date.UTC()
}

func extractAttachments(
	envelope *enmime.Envelope,
) []domain.Attachment {

	parts := files(envelope)

	attachments := make(
		[]domain.Attachment,
		0,
		len(parts),
	)

	for index, part := range parts {
		contentType := part.ContentType

		if contentType == "" {
			contentType = http.DetectContentType(
				part.Content,
			)
		}

		attachments = append(
			attachments,
			domain.Attachment{
				Index:       index,
				Filename:    part.FileName,
				ContentType: contentType,
				Content:     part.Content,
			},
		)
	}

	return attachments
}

func extractInlines(
	envelope *enmime.Envelope,
) []domain.InlineAttachment {

	inlines := make(
		[]domain.InlineAttachment,
		0,
	)

	known := make(map[string]bool)

	groups := [][]*enmime.Part{
		envelope.Inlines,
		envelope.OtherParts,
		envelope.Attachments,
	}

	for _, parts := range groups {
		for _, part := range parts {

			contentID := strings.Trim(
				strings.TrimSpace(part.ContentID),
				"<>",
			)

			if contentID == "" || known[contentID] {
				continue
			}

			contentType := imageType(part)

			if contentType == "" {
				continue
			}

			inlines = append(
				inlines,
				domain.InlineAttachment{
					ContentID:   contentID,
					ContentType: contentType,
					Content:     part.Content,
				},
			)

			known[contentID] = true
		}
	}

	return inlines
}

func extractDTE(message *domain.Message) {

	for _, attachment := range message.Attachments {

		filename := strings.ToLower(
			attachment.Filename,
		)

		if !strings.HasSuffix(filename, ".json") {
			continue
		}

		doc, err := dte.Parse(attachment.Content)

		if err != nil {
			continue
		}

		code := strings.TrimSpace(
			doc.Identificacion.CodigoGeneracion,
		)

		if code == "" {
			continue
		}

		message.DTE = attachment.Content
		message.DTEIndex = attachment.Index
		message.CodigoGeneracion = strings.ToUpper(code)

		return
	}
}
