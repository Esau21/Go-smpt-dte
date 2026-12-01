package main

import (
	"context"
	"log"

	"github.com/Esau21/Go-smpt-dte/internal/bucket"
	"github.com/Esau21/Go-smpt-dte/internal/db"
	"github.com/Esau21/Go-smpt-dte/internal/invoices"
	"github.com/Esau21/Go-smpt-dte/internal/mail"
	"github.com/Esau21/Go-smpt-dte/internal/memory"
	"github.com/Esau21/Go-smpt-dte/internal/router"
	"github.com/Esau21/Go-smpt-dte/internal/store"
	mail_sync "github.com/Esau21/Go-smpt-dte/internal/sync"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
)

func runApp(ctx context.Context) error {

	origin, err := validations.RequiredEnv(
		"PUBLIC_ORIGIN",
	)

	if err != nil {
		return err
	}

	afterLogin, err := validations.RequiredEnv(
		"AFTER_LOGIN_PATH",
	)

	if err != nil {
		return err
	}

	// Proveedor de correo.
	mailClient, err := mail.NewMail(
		origin,
		afterLogin,
	)

	if err != nil {
		return err
	}

	// MongoDB: única conexión.
	database, err := db.NewDatabase(ctx)

	if err != nil {
		return err
	}

	log.Println("MongoDB initialized")

	// Repositorio de facturas sobre MongoDB.
	invoiceStore, err := store.Open(
		ctx,
		database.MongoDatabase(),
	)

	if err != nil {
		return err
	}

	log.Println("Invoice repository initialized")

	// Cloud Storage.
	bucketName, err := validations.RequiredEnv(
		"FILES_BUCKET",
	)

	if err != nil {
		return err
	}

	files, err := bucket.Open(
		ctx,
		bucketName,
	)

	if err != nil {
		return err
	}

	log.Println(
		"Cloud Storage initialized:",
		bucketName,
	)

	// Facturas y documentos.
	invoiceHandlers := &invoices.Handlers{
		Store:  invoiceStore,
		Mail:   mailClient,
		Bucket: files,
	}

	// Sincronización.
	syncService := mail_sync.NewService(
		database,
		files,
		invoiceHandlers,
	)

	syncHandlers := &mail_sync.Handlers{
		Service: syncService,
		Mail:    mailClient,
	}

	log.Println("Mail Sync Service initialized")

	// Router.
	r := &router.Routes{
		Mail:     mailClient,
		Database: database,
		Invoices: invoiceHandlers,
		Sync:     syncHandlers,
		Messages: &mail_sync.MessageHandlers{
			Messages: database,
			Objects:  files,
			Mail:     mailClient,
		},
	}

	r.Routes = r.SetupRouter()
	r.Run()

	return nil
}

func main() {

	memory.Limit()

	ctx := context.Background()

	if err := runApp(ctx); err != nil {
		log.Fatal("Error: ", err)
	}
}
