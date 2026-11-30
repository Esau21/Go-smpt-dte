package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type aggregateRow struct {
	Key    string `bson:"_id"`
	Nombre string `bson:"nombre"`
	Totals `bson:",inline"`
}

func signedSum(field string) bson.M {

	sign := bson.M{
		"$cond": bson.A{
			bson.M{
				"$eq": bson.A{"$tipoDte", "05"},
			},
			-1,
			1,
		},
	}

	return bson.M{
		"$sum": bson.M{
			"$multiply": bson.A{
				bson.M{
					"$toDecimal": "$" + field,
				},
				sign,
			},
		},
	}
}

func totalsGroup(id any) bson.M {

	return bson.M{
		"_id":     id,
		"count":   bson.M{"$sum": 1},
		"gravado": signedSum("gravado"),
		"iva":     signedSum("iva"),
		"total":   signedSum("total"),
	}
}

func roundedField(field string) bson.M {

	return bson.M{
		"$toDouble": bson.M{
			"$round": bson.A{"$" + field, 2},
		},
	}
}

func totalsProjection() bson.M {

	return bson.M{
		"_id":     1,
		"nombre":  1,
		"count":   1,
		"gravado": roundedField("gravado"),
		"iva":     roundedField("iva"),
		"total":   roundedField("total"),
	}
}

func (s *Store) aggregate(
	ctx context.Context,
	pipeline mongo.Pipeline,
) ([]aggregateRow, error) {

	cursor, err := s.invoices.Aggregate(
		ctx,
		pipeline,
	)

	if err != nil {
		return nil, err
	}

	defer cursor.Close(ctx)

	rows := make([]aggregateRow, 0)

	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}

	return rows, nil
}

func (s *Store) calculateTotals(
	ctx context.Context,
	filter bson.M,
) (Totals, error) {

	rows, err := s.aggregate(
		ctx,
		mongo.Pipeline{
			bson.D{{Key: "$match", Value: filter}},
			bson.D{{Key: "$group", Value: totalsGroup("all")}},
			bson.D{{Key: "$project", Value: totalsProjection()}},
		},
	)

	if err != nil {
		return Totals{}, err
	}

	if len(rows) == 0 {
		return Totals{}, nil
	}

	return rows[0].Totals, nil
}

func (s *Store) Summary(
	ctx context.Context,
	owner string,
	since string,
) (Summary, error) {

	out := Summary{
		Months:     []MonthTotal{},
		Issuers:    []IssuerTotal{},
		ByStatus:   map[string]int{},
		Categories: []string{},
	}

	filter := bson.M{
		"owner": owner,
		"fecha": bson.M{"$gte": since},
	}

	// Totales agrupados por mes.
	months, err := s.aggregate(
		ctx,
		mongo.Pipeline{
			bson.D{{Key: "$match", Value: filter}},
			bson.D{
				{
					Key: "$group",
					Value: totalsGroup(
						bson.M{
							"$substrBytes": bson.A{
								"$fecha", 0, 7,
							},
						},
					),
				},
			},
			bson.D{{Key: "$project", Value: totalsProjection()}},
			bson.D{{Key: "$sort", Value: bson.M{"_id": 1}}},
		},
	)

	if err != nil {
		return out, err
	}

	for _, row := range months {
		out.Months = append(
			out.Months,
			MonthTotal{
				Month:  row.Key,
				Totals: row.Totals,
			},
		)
	}

	// Los seis principales proveedores.
	issuerGroup := totalsGroup("$emisorNit")

	issuerGroup["nombre"] = bson.M{
		"$max": "$emisorNombre",
	}

	issuers, err := s.aggregate(
		ctx,
		mongo.Pipeline{
			bson.D{{Key: "$match", Value: filter}},
			bson.D{{Key: "$group", Value: issuerGroup}},
			bson.D{{Key: "$project", Value: totalsProjection()}},
			bson.D{{Key: "$sort", Value: bson.D{
				{Key: "total", Value: -1},
				{Key: "_id", Value: 1},
			}}},
			bson.D{{Key: "$limit", Value: 6}},
		},
	)

	if err != nil {
		return out, err
	}

	for _, row := range issuers {
		out.Issuers = append(
			out.Issuers,
			IssuerTotal{
				Nombre: row.Nombre,
				NIT:    row.Key,
				Totals: row.Totals,
			},
		)
	}

	// Cantidad de facturas por estado.
	statuses, err := s.aggregate(
		ctx,
		mongo.Pipeline{
			bson.D{{Key: "$match", Value: bson.M{
				"owner": owner,
			}}},
			bson.D{{Key: "$group", Value: bson.M{
				"_id":   "$status",
				"count": bson.M{"$sum": 1},
			}}},
		},
	)

	if err != nil {
		return out, err
	}

	for _, row := range statuses {
		out.ByStatus[row.Key] = row.Count
	}

	// Categorías utilizadas por el usuario.
	categories, err := s.aggregate(
		ctx,
		mongo.Pipeline{
			bson.D{{Key: "$match", Value: bson.M{
				"owner": owner,
				"category": bson.M{
					"$ne": "",
				},
			}}},
			bson.D{{Key: "$group", Value: bson.M{
				"_id": "$category",
			}}},
			bson.D{{Key: "$sort", Value: bson.M{
				"_id": 1,
			}}},
		},
	)

	if err != nil {
		return out, err
	}

	for _, row := range categories {
		out.Categories = append(
			out.Categories,
			row.Key,
		)
	}

	return out, nil
}
