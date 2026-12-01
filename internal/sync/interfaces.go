package sync

import (
	"context"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
)

type MessageRepository interface {
	KnownMessages(ctx context.Context, owner string, ids []string) (map[string]bool, error)
	UpsertMessage(ctx context.Context, message domain.Message) (bool, error)
	MarkScanned(ctx context.Context, owner string, messageID string, status domain.ScanStatus) error
}

type ObjectStorage interface {
	Put(
		ctx context.Context,
		key string,
		content []byte,
		contentType string,
	) error
}

type InvoiceRepository interface {
	ImportDTE(
		ctx context.Context,
		owner string,
		message *mailbox.Message,
	) (bool, error)
}
