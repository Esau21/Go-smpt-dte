package store

import (
	"context"
	"errors"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Taxpayer es el contribuyente dueño de la cuenta: a nombre de quién llegan
// las facturas.
type Taxpayer struct {
	Documento string // NIT o DUI, solo dígitos
	NRC       string
	Nombre    string
}

// Digits deja solo los dígitos de un documento: el mismo NIT o DUI llega
// escrito con y sin guiones según el emisor.
func Digits(document string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, document)
}

// Issued dice si este contribuyente emitió la factura, es decir, si para él
// es una venta y no una compra.
func (t Taxpayer) Issued(i Invoice) bool {
	if t.Documento != "" && Digits(i.EmisorNIT) == t.Documento {
		return true
	}
	return t.NRC != "" && strings.TrimSpace(i.EmisorNRC) == t.NRC
}

// Taxpayer deduce quién es el dueño de la cuenta: el receptor cuyo documento
// más se repite entre todas sus facturas. Devuelve un Taxpayer vacío si
// ninguna factura trae el documento del receptor.
func (s *Store) Taxpayer(ctx context.Context, owner string) (Taxpayer, error) {
	if owner == "" {
		return Taxpayer{}, errors.New("owner is required")
	}

	cursor, err := s.invoices.Aggregate(ctx, mongo.Pipeline{
		bson.D{{Key: "$match", Value: bson.M{"owner": owner}}},
		bson.D{{Key: "$group", Value: bson.M{
			"_id": bson.M{
				"doc":    "$receptorDoc",
				"nrc":    "$receptorNrc",
				"nombre": "$receptorNombre",
			},
			"n": bson.M{"$sum": 1},
		}}},
	})
	if err != nil {
		return Taxpayer{}, err
	}
	defer cursor.Close(ctx)

	var rows []struct {
		ID struct {
			Doc    string `bson:"doc"`
			NRC    string `bson:"nrc"`
			Nombre string `bson:"nombre"`
		} `bson:"_id"`
		N int `bson:"n"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return Taxpayer{}, err
	}

	// El mismo documento aparece con varios nombres ("ZELAYA, EDGAR",
	// "Edgar Zelaya"): se suman por documento y se toma el nombre más usado.
	type tally struct {
		total, best int
		taxpayer    Taxpayer
	}
	found := map[string]*tally{}
	var top *tally
	for _, row := range rows {
		document := Digits(row.ID.Doc)
		if document == "" {
			continue
		}
		t := found[document]
		if t == nil {
			t = &tally{taxpayer: Taxpayer{Documento: document}}
			found[document] = t
		}
		t.total += row.N
		if row.N > t.best {
			t.best = row.N
			t.taxpayer.Nombre = strings.TrimSpace(row.ID.Nombre)
		}
		if nrc := strings.TrimSpace(row.ID.NRC); nrc != "" {
			t.taxpayer.NRC = nrc
		}
		if top == nil || t.total > top.total ||
			(t.total == top.total && document < top.taxpayer.Documento) {
			top = t
		}
	}
	if top == nil {
		return Taxpayer{}, nil
	}
	return top.taxpayer, nil
}
