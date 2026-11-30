package main

import (
	"context"
	"log"

	"github.com/Esau21/Go-smpt-dte/internal/bucket"
	"github.com/Esau21/Go-smpt-dte/internal/db"
	"github.com/Esau21/Go-smpt-dte/internal/invoices"
	"github.com/Esau21/Go-smpt-dte/internal/mail"
	"github.com/Esau21/Go-smpt-dte/internal/router"
	"github.com/Esau21/Go-smpt-dte/internal/store"
	mail_sync "github.com/Esau21/Go-smpt-dte/internal/sync"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
)

func runApp(ctx context.Context) error {
	r := &router.Routes{}

	origin, err := validations.RequiredEnv("PUBLIC_ORIGIN")
	if err != nil {
		return err
	}

	afterLogin, err := validations.RequiredEnv("AFTER_LOGIN_PATH")
	if err != nil {
		return err
	}

	// Proveedor de correo.
	mailClient, err := mail.NewMail(origin, afterLogin)
	if err != nil {
		return err
	}

	// MongoDB.
	database, err := db.NewDatabase(ctx)
	if err != nil {
		return err
	}

	// PostgreSQL.
	var invoiceStore *store.Store

	if dsn, err := validations.RequiredEnv("DB_STRING"); err != nil {
		log.Println("Warning: DB_STRING no configurado; las facturas quedan deshabilitadas")
	} else if invoiceStore, err = store.Open(ctx, dsn); err != nil {
		log.Println("Warning: base de datos no disponible:", err)
		invoiceStore = nil
	}

	if invoiceStore != nil {
		defer invoiceStore.Close()
	}

	// Handler de facturas.
	invoiceHandlers := &invoices.Handlers{
		Store: invoiceStore,
		Mail:  mailClient,
	}

	// Cloud Storage.
	if name, err := validations.RequiredEnv("FILES_BUCKET"); err != nil {
		log.Println("Warning: FILES_BUCKET no configurado; los archivos se guardan en la base de datos")
	} else if files, err := bucket.Open(ctx, name); err != nil {
		log.Println("Warning: bucket no disponible:", err)
	} else {
		invoiceHandlers.Bucket = files
	}

	// Handler de sincronización.
	syncHandlers := &mail_sync.Handlers{
		Mail: mailClient,
	}

	// La sincronización requiere los tres almacenamientos.
	if invoiceStore != nil &&
		invoiceHandlers.Bucket != nil {

		syncHandlers.Service = mail_sync.NewService(
			database,
			invoiceHandlers.Bucket,
			invoiceHandlers,
		)

		log.Println("Mail Sync Service initialized")

	} else {
		log.Println("Warning: Mail Sync Service unavailable")
	}

	// Inyección de dependencias.
	r.Mail = mailClient
	r.Database = database
	r.Invoices = invoiceHandlers
	r.Sync = syncHandlers

	// Configurar e iniciar el servidor.
	r.Routes = r.SetupRouter()
	r.Run()

	return nil
}

func main() {
	ctx := context.Background()

	if err := runApp(ctx); err != nil {
		log.Fatal("Error: ", err)
	}
}
