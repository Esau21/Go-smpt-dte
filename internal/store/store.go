package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Store struct {
	database *mongo.Database
	invoices *mongo.Collection
	files    *mongo.Collection
	messages *mongo.Collection
	counters *mongo.Collection
}

func Open(
	ctx context.Context,
	database *mongo.Database,
) (*Store, error) {

	if database == nil {
		return nil, errors.New("mongodb database required")
	}

	s := &Store{
		database: database,
		invoices: database.Collection("invoices"),
		files:    database.Collection("saved_files"),
		messages: database.Collection("messages"),
		counters: database.Collection("counters"),
	}

	if err := s.createIndexes(ctx); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *Store) createIndexes(ctx context.Context) error {

	indexes := []struct {
		collection *mongo.Collection
		models     []mongo.IndexModel
	}{
		{
			collection: s.invoices,
			models: []mongo.IndexModel{
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "codigoGeneracion", Value: 1},
					},
					Options: options.Index().SetUnique(true),
				},
				{
					Keys: bson.D{
						{Key: "id", Value: 1},
					},
					Options: options.Index().SetUnique(true),
				},
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "fecha", Value: -1},
						{Key: "hora", Value: -1},
						{Key: "id", Value: -1},
					},
				},
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "status", Value: 1},
					},
				},
			},
		},
		{
			collection: s.files,
			models: []mongo.IndexModel{
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "messageId", Value: 1},
						{Key: "index", Value: 1},
					},
					Options: options.Index().SetUnique(true),
				},
				{
					Keys: bson.D{
						{Key: "id", Value: 1},
					},
					Options: options.Index().SetUnique(true),
				},
				{
					Keys: bson.D{
						{Key: "owner", Value: 1},
						{Key: "createdAt", Value: -1},
					},
				},
			},
		},
	}

	for _, item := range indexes {
		if _, err := item.collection.Indexes().
			CreateMany(ctx, item.models); err != nil {

			return fmt.Errorf(
				"indexes %s: %w",
				item.collection.Name(),
				err,
			)
		}
	}

	return nil
}

// nextID genera IDs numéricos de forma atómica.
func (s *Store) nextID(
	ctx context.Context,
	collection string,
) (int64, error) {

	var counter struct {
		Sequence int64 `bson:"sequence"`
	}

	err := s.counters.FindOneAndUpdate(
		ctx,
		bson.M{"_id": collection},
		bson.M{
			"$inc": bson.M{"sequence": 1},
		},
		options.FindOneAndUpdate().
			SetUpsert(true).
			SetReturnDocument(options.After),
	).Decode(&counter)

	return counter.Sequence, err
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

// Upsert guarda una factura sin sobrescribir
// las anotaciones que realizó el usuario.
func (s *Store) Upsert(
	ctx context.Context,
	owner string,
	invoice Invoice,
) (bool, error) {

	invoice.CodigoGeneracion = strings.ToUpper(
		strings.TrimSpace(invoice.CodigoGeneracion),
	)

	if owner == "" || invoice.CodigoGeneracion == "" {
		return false, errors.New("invalid invoice identity")
	}

	invoice.NoSujeto = roundMoney(invoice.NoSujeto)
	invoice.Exento = roundMoney(invoice.Exento)
	invoice.Gravado = roundMoney(invoice.Gravado)
	invoice.IVA = roundMoney(invoice.IVA)
	invoice.IVAPercibido = roundMoney(invoice.IVAPercibido)
	invoice.IVARetenido = roundMoney(invoice.IVARetenido)
	invoice.Total = roundMoney(invoice.Total)

	raw, err := bson.Marshal(invoice)
	if err != nil {
		return false, err
	}

	var fields bson.M

	if err := bson.Unmarshal(raw, &fields); err != nil {
		return false, err
	}

	// Estos campos solo se establecen al insertar.
	for _, key := range []string{
		"id",
		"status",
		"category",
		"notes",
		"messageId",
		"mailFrom",
		"mailSubject",
	} {
		delete(fields, key)
	}

	now := time.Now().UTC()

	fields["updatedAt"] = now

	filter := bson.M{
		"owner":            owner,
		"codigoGeneracion": invoice.CodigoGeneracion,
	}

	// Si ya existe, no necesitamos generar otro ID.
	existing, err := s.invoices.UpdateOne(
		ctx,
		filter,
		bson.M{"$set": fields},
	)

	if err != nil {
		return false, err
	}

	if existing.MatchedCount > 0 {
		return false, nil
	}

	id, err := s.nextID(ctx, "invoices")
	if err != nil {
		return false, err
	}

	result, err := s.invoices.UpdateOne(
		ctx,
		filter,
		bson.M{
			"$set": fields,
			"$setOnInsert": bson.M{
				"id":          id,
				"owner":       owner,
				"status":      "pendiente",
				"category":    "",
				"notes":       "",
				"messageId":   invoice.MessageID,
				"mailFrom":    invoice.MailFrom,
				"mailSubject": invoice.MailSubject,
				"createdAt":   now,
			},
		},
		options.UpdateOne().SetUpsert(true),
	)

	if mongo.IsDuplicateKeyError(err) {
		result, err = s.invoices.UpdateOne(
			ctx,
			filter,
			bson.M{"$set": fields},
		)

		if err == nil && result.MatchedCount == 0 {
			return false, errors.New("invoice ID conflict")
		}
	}

	if err != nil {
		return false, err
	}

	return result.UpsertedCount > 0, nil
}

func invoiceFilter(owner string, f Filter) bson.M {

	query := bson.M{"owner": owner}
	dates := bson.M{}

	if f.From != "" {
		dates["$gte"] = f.From
	}

	if f.To != "" {
		dates["$lte"] = f.To
	}

	if len(dates) > 0 {
		query["fecha"] = dates
	}

	if f.Status != "" {
		query["status"] = f.Status
	}

	if f.Tipo != "" {
		query["tipoDte"] = f.Tipo
	}

	if f.Search != "" {

		pattern := bson.Regex{
			Pattern: regexp.QuoteMeta(f.Search),
			Options: "i",
		}

		query["$or"] = bson.A{
			bson.M{"emisorNombre": pattern},
			bson.M{"emisorNit": pattern},
			bson.M{"emisorNrc": pattern},
			bson.M{"numeroControl": pattern},
			bson.M{"category": pattern},
		}
	}

	return query
}

func (s *Store) List(
	ctx context.Context,
	owner string,
	f Filter,
) ([]Invoice, Totals, error) {

	if owner == "" || f.Offset < 0 || f.Limit < 0 {
		return nil, Totals{}, errors.New("invalid filter")
	}

	query := invoiceFilter(owner, f)

	totals, err := s.calculateTotals(ctx, query)
	if err != nil {
		return nil, totals, err
	}

	opts := options.Find().SetSort(bson.D{
		{Key: "fecha", Value: -1},
		{Key: "hora", Value: -1},
		{Key: "id", Value: -1},
	})

	if f.Limit > 0 {
		opts.SetLimit(int64(f.Limit))
		opts.SetSkip(int64(f.Offset))
	}

	cursor, err := s.invoices.Find(ctx, query, opts)

	if err != nil {
		return nil, totals, err
	}

	defer cursor.Close(ctx)

	items := make([]Invoice, 0)

	if err := cursor.All(ctx, &items); err != nil {
		return nil, totals, err
	}

	return items, totals, nil
}

func (s *Store) Update(
	ctx context.Context,
	owner string,
	id int64,
	patch Patch,
) (Invoice, error) {

	var invoice Invoice

	if owner == "" || id <= 0 {
		return invoice, ErrNotFound
	}

	fields := bson.M{
		"updatedAt": time.Now().UTC(),
	}

	if patch.Status != nil {
		fields["status"] = *patch.Status
	}

	if patch.Category != nil {
		fields["category"] = *patch.Category
	}

	if patch.Notes != nil {
		fields["notes"] = *patch.Notes
	}

	err := s.invoices.FindOneAndUpdate(
		ctx,
		bson.M{
			"owner": owner,
			"id":    id,
		},
		bson.M{"$set": fields},
		options.FindOneAndUpdate().
			SetReturnDocument(options.After),
	).Decode(&invoice)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return invoice, ErrNotFound
	}

	return invoice, err
}
