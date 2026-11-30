package store

import (
	"errors"
	"time"
)

var ErrNotFound = errors.New("document not found")

var Statuses = []string{
	"pendiente",
	"revisada",
	"pagada",
}

type Invoice struct {
	ID               int64   `bson:"id" json:"id"`
	CodigoGeneracion string  `bson:"codigoGeneracion" json:"codigoGeneracion"`
	NumeroControl    string  `bson:"numeroControl" json:"numeroControl"`
	TipoDte          string  `bson:"tipoDte" json:"tipoDte"`
	Ambiente         string  `bson:"ambiente" json:"ambiente"`
	Fecha            string  `bson:"fecha" json:"fecha"`
	Hora             string  `bson:"hora" json:"hora"`
	Moneda           string  `bson:"moneda" json:"moneda"`
	EmisorNIT        string  `bson:"emisorNit" json:"emisorNit"`
	EmisorNRC        string  `bson:"emisorNrc" json:"emisorNrc"`
	EmisorNombre     string  `bson:"emisorNombre" json:"emisorNombre"`
	ReceptorDoc      string  `bson:"receptorDoc" json:"receptorDoc"`
	ReceptorNRC      string  `bson:"receptorNrc" json:"receptorNrc"`
	ReceptorNombre   string  `bson:"receptorNombre" json:"receptorNombre"`
	NoSujeto         float64 `bson:"noSujeto" json:"noSujeto"`
	Exento           float64 `bson:"exento" json:"exento"`
	Gravado          float64 `bson:"gravado" json:"gravado"`
	IVA              float64 `bson:"iva" json:"iva"`
	IVAPercibido     float64 `bson:"ivaPercibido" json:"ivaPercibido"`
	IVARetenido      float64 `bson:"ivaRetenido" json:"ivaRetenido"`
	Total            float64 `bson:"total" json:"total"`
	Sello            string  `bson:"sello" json:"sello"`
	MessageID        string  `bson:"messageId" json:"messageId"`
	MailFrom         string  `bson:"mailFrom" json:"mailFrom"`
	MailSubject      string  `bson:"mailSubject" json:"mailSubject"`
	Status           string  `bson:"status" json:"status"`
	Category         string  `bson:"category" json:"category"`
	Notes            string  `bson:"notes" json:"notes"`
}

type Filter struct {
	From   string
	To     string
	Status string
	Tipo   string
	Search string
	Limit  int
	Offset int
}

type Patch struct {
	Status   *string `json:"status"`
	Category *string `json:"category"`
	Notes    *string `json:"notes"`
}

type Totals struct {
	Count   int     `bson:"count" json:"count"`
	Gravado float64 `bson:"gravado" json:"gravado"`
	IVA     float64 `bson:"iva" json:"iva"`
	Total   float64 `bson:"total" json:"total"`
}

type MonthTotal struct {
	Month string `json:"month"`
	Totals
}

type IssuerTotal struct {
	Nombre string `json:"nombre"`
	NIT    string `json:"nit"`
	Totals
}

type Summary struct {
	Months     []MonthTotal   `json:"months"`
	Issuers    []IssuerTotal  `json:"issuers"`
	ByStatus   map[string]int `json:"byStatus"`
	Categories []string       `json:"categories"`
}

type SavedFile struct {
	ID          int64     `bson:"id" json:"id"`
	MessageID   string    `bson:"messageId" json:"messageId"`
	Index       int       `bson:"index" json:"index"`
	Filename    string    `bson:"filename" json:"filename"`
	ContentType string    `bson:"contentType" json:"contentType"`
	Size        int64     `bson:"size" json:"size"`
	MailFrom    string    `bson:"mailFrom" json:"mailFrom"`
	MailSubject string    `bson:"mailSubject" json:"mailSubject"`
	CreatedAt   time.Time `bson:"createdAt" json:"createdAt"`
	Path        string    `bson:"objectKey" json:"path"`
}
