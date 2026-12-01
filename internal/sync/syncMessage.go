package sync

import (
	"context"
	"errors"
	"fmt"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
)

func (s *Service) syncMessage(
	ctx context.Context,
	owner string,
	message *domain.Message,
) (bool, error) {

	// Evitamos almacenar cuerpos excesivamente grandes
	// cerca del límite de documentos de MongoDB.
	if len(message.Text)+len(message.HTML) > 8<<20 {
		return false, errors.New(
			"message body exceeds sync limit",
		)
	}

	// 1. Subir todos los adjuntos a GCS.
	attachments, dteKey, err := s.uploadAttachments(
		ctx,
		owner,
		message,
	)

	if err != nil {
		return false, err
	}

	if dteKey == "" {
		return false, errors.New(
			"DTE attachment not found",
		)
	}

	// 2. Subir imágenes incrustadas.
	inlines, err := s.uploadInlines(
		ctx,
		owner,
		message,
	)

	if err != nil {
		return false, err
	}

	// 3. Registrar la factura en PostgreSQL.
	imported, err := s.invoices.ImportDTE(
		ctx,
		owner,
		&mailbox.Message{
			ID:      message.ID,
			From:    message.From,
			Subject: message.Subject,
			DTE:     message.DTE,
		},
	)

	if err != nil {
		return false, fmt.Errorf(
			"import invoice: %w",
			err,
		)
	}

	// 4. Construir el documento de MongoDB.
	document := domain.Message{
		Owner:      owner,
		ID:         message.ID,
		ThreadID:   message.ThreadID,
		Provider:   message.Provider,
		From:       message.From,
		To:         message.To,
		Subject:    message.Subject,
		Date:       message.Date,
		Text:       message.Text,
		HTML:       message.HTML,
		ReceivedAt: message.ReceivedAt,

		CodigoGeneracion: message.CodigoGeneracion,
		DTEObjectKey:     dteKey,
		Attachments:      attachments,
		Inlines:          inlines,
	}

	// 5. Guardar el correo en MongoDB.
	_, err = s.messages.UpsertMessage(
		ctx,
		document,
	)

	if err != nil {
		return false, fmt.Errorf(
			"save message: %w",
			err,
		)
	}

	// 6. Marcarlo como procesado solamente
	// cuando todas las operaciones finalizaron.
	err = s.messages.MarkScanned(
		ctx,
		owner,
		message.ID,
		domain.ScanImported,
	)

	if err != nil {
		return false, fmt.Errorf(
			"mark message scanned: %w",
			err,
		)
	}

	return imported, nil
}
