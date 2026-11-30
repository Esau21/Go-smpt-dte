package domain

import "time"

type ScanStatus string

const (
	ScanImported ScanStatus = "imported"
	ScanNoDTE    ScanStatus = "no_dte"
)

type ScannedMessage struct {
	Owner     string     `bson:"owner"`
	MessageID string     `bson:"messageId"`
	Status    ScanStatus `bson:"status"`
	ScannedAt time.Time  `bson:"scannedAt"`
}
