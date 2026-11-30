package db_mongo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
)

func testMongoClient(t *testing.T) *MongoClient {
	t.Helper()

	uri := os.Getenv("MONGODB_TEST_URI")

	if uri == "" {
		t.Skip("MONGODB_TEST_URI is not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	MongoClient, err := SetupMongo(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := MongoClient.database.Drop(ctx); err != nil {
			t.Errorf("drop test database: %v", err)
		}

		if err := MongoClient.Close(ctx); err != nil {
			t.Errorf("close mongodb: %v", err)
		}
	})

	return MongoClient
}

func testMessage(owner, id string) domain.Message {
	return domain.Message{
		Owner:      owner,
		ID:         id,
		Provider:   "gmail",
		ThreadID:   "thread-001",
		From:       "facturacion@example.com",
		To:         "usuario@example.com",
		Subject:    "Factura electrónica",
		Text:       "Adjuntamos su factura",
		HTML:       "<p>Adjuntamos su factura</p>",
		ReceivedAt: time.Now().UTC(),
		Attachments: []domain.Attachment{
			{
				Index:       0,
				Filename:    "factura.pdf",
				ContentType: "application/pdf",
				ObjectKey:   "test/factura.pdf",
				Size:        1024,
			},
		},
	}
}

func TestConnection(t *testing.T) {
	MongoClient := testMongoClient(t)

	if err := MongoClient.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertMessage(t *testing.T) {
	MongoClient := testMongoClient(t)
	ctx := context.Background()

	message := testMessage("gmail:user-001", "msg-001")

	inserted, err := MongoClient.UpsertMessage(ctx, message)

	if err != nil {
		t.Fatal(err)
	}

	if !inserted {
		t.Fatal("expected a new message")
	}

	result, err := MongoClient.GetMessage(
		ctx,
		message.Owner,
		message.ID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Subject != message.Subject {
		t.Fatal("unexpected subject")
	}

	if len(result.Attachments) != 1 {
		t.Fatal("expected one attachment")
	}
}

func TestUpsertMessageNoDuplicates(t *testing.T) {
	MongoClient := testMongoClient(t)
	ctx := context.Background()

	message := testMessage("gmail:user-001", "msg-001")

	if _, err := MongoClient.UpsertMessage(ctx, message); err != nil {
		t.Fatal(err)
	}

	message.Subject = "Factura actualizada"

	inserted, err := MongoClient.UpsertMessage(ctx, message)

	if err != nil {
		t.Fatal(err)
	}

	if inserted {
		t.Fatal("message should not be inserted again")
	}

	count, err := MongoClient.CountMessages(ctx, message.Owner)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected 1 message, got %d", count)
	}

	result, err := MongoClient.GetMessage(
		ctx,
		message.Owner,
		message.ID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Subject != "Factura actualizada" {
		t.Fatal("message was not updated")
	}
}

func TestMessageNotFound(t *testing.T) {
	MongoClient := testMongoClient(t)

	_, err := MongoClient.GetMessage(
		context.Background(),
		"gmail:user-001",
		"non-existent",
	)

	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestOwnerIsolation(t *testing.T) {
	MongoClient := testMongoClient(t)
	ctx := context.Background()

	message := testMessage("gmail:user-001", "msg-001")

	if _, err := MongoClient.UpsertMessage(ctx, message); err != nil {
		t.Fatal(err)
	}

	_, err := MongoClient.GetMessage(
		ctx,
		"gmail:user-002",
		message.ID,
	)

	if !errors.Is(err, ErrNotFound) {
		t.Fatal("another user accessed the message")
	}

	messages, err := MongoClient.ListMessages(
		ctx,
		"gmail:user-002",
		10,
		0,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(messages) != 0 {
		t.Fatal("another user's messages were returned")
	}

	// El mismo ID puede existir en otra cuenta.
	message.Owner = "gmail:user-002"

	inserted, err := MongoClient.UpsertMessage(ctx, message)

	if err != nil || !inserted {
		t.Fatalf("expected independent message: %v", err)
	}
}

func TestListMessages(t *testing.T) {
	MongoClient := testMongoClient(t)
	ctx := context.Background()

	owner := "gmail:user-001"

	first := testMessage(owner, "msg-001")
	first.ReceivedAt = time.Now().Add(-time.Hour)

	second := testMessage(owner, "msg-002")
	second.ReceivedAt = time.Now()

	if _, err := MongoClient.UpsertMessage(ctx, first); err != nil {
		t.Fatal(err)
	}

	if _, err := MongoClient.UpsertMessage(ctx, second); err != nil {
		t.Fatal(err)
	}

	messages, err := MongoClient.ListMessages(ctx, owner, 1, 0)
	if err != nil {
		t.Fatal(err)
	}

	if len(messages) != 1 || messages[0].ID != "msg-002" {
		t.Fatal("unexpected first page")
	}

	messages, err = MongoClient.ListMessages(ctx, owner, 1, 1)
	if err != nil {
		t.Fatal(err)
	}

	if len(messages) != 1 || messages[0].ID != "msg-001" {
		t.Fatal("unexpected second page")
	}
}

func TestKnownMessages(t *testing.T) {
	MongoClient := testMongoClient(t)
	ctx := context.Background()

	owner := "gmail:user-001"

	err := MongoClient.MarkScanned(
		ctx,
		owner,
		"msg-001",
		domain.ScanImported,
	)

	if err != nil {
		t.Fatal(err)
	}

	err = MongoClient.MarkScanned(
		ctx,
		owner,
		"msg-002",
		domain.ScanNoDTE,
	)

	if err != nil {
		t.Fatal(err)
	}

	known, err := MongoClient.KnownMessages(
		ctx,
		owner,
		[]string{"msg-001", "msg-002", "msg-003"},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !known["msg-001"] {
		t.Fatal("msg-001 should be known")
	}

	if !known["msg-002"] {
		t.Fatal("msg-002 should be known")
	}

	if known["msg-003"] {
		t.Fatal("msg-003 should not be known")
	}

	known, err = MongoClient.KnownMessages(
		ctx,
		"gmail:user-002",
		[]string{"msg-001", "msg-002"},
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(known) != 0 {
		t.Fatal("scanned messages are not isolated")
	}
}

func TestInvalidScanStatus(t *testing.T) {
	MongoClient := testMongoClient(t)

	err := MongoClient.MarkScanned(
		context.Background(),
		"gmail:user-001",
		"msg-001",
		domain.ScanStatus("failed"),
	)

	if !errors.Is(err, ErrInvalidScanStatus) {
		t.Fatalf("expected invalid status error, got %v", err)
	}
}
