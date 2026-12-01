package sync

import (
	"errors"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
)

var (
	ErrInvalidAccount = errors.New("invalid mail account")
	ErrInvalidLimit   = errors.New("invalid sync limit")
	ErrSource         = errors.New("mail provider error")
)

const (
	DefaultPageSize = 10
	MaxPageSize     = 25
)

type Service struct {
	messages MessageRepository
	objects  ObjectStorage
	invoices InvoiceRepository
}

func NewService(
	messages MessageRepository,
	objects ObjectStorage,
	invoices InvoiceRepository,
) *Service {

	return &Service{
		messages: messages,
		objects:  objects,
		invoices: invoices,
	}
}

func validateAccount(account mailbox.Account) error {

	if strings.TrimSpace(account.ID) == "" ||
		strings.TrimSpace(account.Provider) == "" {

		return ErrInvalidAccount
	}

	return nil
}
