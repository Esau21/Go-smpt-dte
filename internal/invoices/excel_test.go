package invoices

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Esau21/Go-smpt-dte/internal/store"
	"github.com/xuri/excelize/v2"
)

// cells devuelve todo el texto de una hoja, para buscar qué quedó escrito.
func cells(t *testing.T, content []byte, sheet string) string {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, row := range rows {
		text.WriteString(strings.Join(row, "|") + "\n")
	}
	return text.String()
}

func TestSalesBookSeparatesWhatTheOwnerIssued(t *testing.T) {
	owner := store.Taxpayer{Documento: "06141234567890", NRC: "1234", Nombre: "MI EMPRESA"}
	items := []store.Invoice{
		// Ventas: las emitió el dueño (el NIT llega con y sin guiones).
		{TipoDte: "03", NumeroControl: "CCF-VENTA", EmisorNIT: "0614-123456-789-0", ReceptorNombre: "CLIENTE UNO", Total: 113},
		{TipoDte: "01", NumeroControl: "FAC-VENTA", EmisorNIT: "06141234567890", ReceptorNombre: "CLIENTE DOS", Total: 20},
		{TipoDte: "05", NumeroControl: "NC-VENTA", EmisorNIT: "999", EmisorNRC: "1234", Total: 10},
		// Compra: la emitió otro.
		{TipoDte: "03", NumeroControl: "CCF-COMPRA", EmisorNIT: "06140000000000", EmisorNRC: "77", Total: 50},
	}

	content, err := salesBook(items, owner, "Todas las fechas")
	if err != nil {
		t.Fatal(err)
	}

	taxpayers := cells(t, content, "Ventas a contribuyentes")
	consumers := cells(t, content, "Ventas a consumidor final")

	for _, want := range []string{"CCF-VENTA", "NC-VENTA", "MI EMPRESA"} {
		if !strings.Contains(taxpayers, want) {
			t.Errorf("ventas a contribuyentes: falta %q", want)
		}
	}
	if !strings.Contains(consumers, "FAC-VENTA") {
		t.Error("ventas a consumidor final: falta FAC-VENTA")
	}
	if strings.Contains(taxpayers+consumers, "CCF-COMPRA") {
		t.Error("una compra no debe aparecer en el libro de ventas")
	}
	if strings.Contains(consumers, "CCF-VENTA") || strings.Contains(taxpayers, "FAC-VENTA") {
		t.Error("los documentos quedaron en la hoja equivocada")
	}
}

func TestSalesBookExplainsWhyItIsEmpty(t *testing.T) {
	items := []store.Invoice{{TipoDte: "01", NumeroControl: "FAC-COMPRA", EmisorNIT: "111"}}

	content, err := salesBook(items, store.Taxpayer{Documento: "061846443"}, "Todas las fechas")
	if err != nil {
		t.Fatal(err)
	}
	if text := cells(t, content, "Ventas a consumidor final"); !strings.Contains(text, "061846443") || strings.Contains(text, "FAC-COMPRA") {
		t.Errorf("un libro sin ventas debe decir por qué y no listar compras:\n%s", text)
	}

	// Sin documento del receptor no se sabe quién es el dueño: nada es venta.
	content, err = salesBook(items, store.Taxpayer{}, "Todas las fechas")
	if err != nil {
		t.Fatal(err)
	}
	if text := cells(t, content, "Ventas a contribuyentes"); !strings.Contains(text, "No se pudo identificar") {
		t.Errorf("falta la explicación de que no se identificó al contribuyente:\n%s", text)
	}
}
