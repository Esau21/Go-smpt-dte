package bucket

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"runtime"
	"testing"
)

// TestEmulator prueba subir, leer y borrar contra el emulador local. Se
// omite si no está definido: STORAGE_EMULATOR_HOST=localhost:4443
func TestEmulator(t *testing.T) {
	if os.Getenv("STORAGE_EMULATOR_HOST") == "" {
		t.Skip("STORAGE_EMULATOR_HOST no definido")
	}
	ctx := context.Background()
	b, err := Open(ctx, "bookeep-pruebas")
	if err != nil {
		t.Fatal(err)
	}

	key := Key("prueba@example.com", "2026-11-20", "Proveedor de Prueba", "factura ñ.pdf")
	if err := b.Put(ctx, key, []byte("contenido"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	got, err := b.Get(ctx, key)
	if err != nil || string(got) != "contenido" {
		t.Fatalf("leer: %q %v", got, err)
	}
	if err := b.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Get(ctx, key); err != ErrNotFound {
		t.Errorf("un objeto borrado debe dar ErrNotFound: %v", err)
	}
	if err := b.Delete(ctx, key); err != nil {
		t.Errorf("borrar dos veces no debe fallar: %v", err)
	}
}

// TestPutDoesNotAllocateAChunkPerUpload comprueba que subir archivos pequeños
// no reserva el búfer de 16 MB que la librería usa por defecto en cada subida:
// con cientos de adjuntos por sincronización eso agota la memoria del servicio.
func TestPutDoesNotAllocateAChunkPerUpload(t *testing.T) {
	if os.Getenv("STORAGE_EMULATOR_HOST") == "" {
		t.Skip("STORAGE_EMULATOR_HOST no definido")
	}
	ctx := context.Background()
	b, err := Open(ctx, "bookeep-pruebas")
	if err != nil {
		t.Fatal(err)
	}

	const uploads = 20
	content := bytes.Repeat([]byte("x"), 30<<10) // un PDF de factura pesa unos 30 KB

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range uploads {
		key := Key("memoria@example.com", "2026-11-20", "Proveedor", fmt.Sprintf("factura-%d.pdf", i))
		if err := b.Put(ctx, key, content, "application/pdf"); err != nil {
			t.Fatal(err)
		}
		defer b.Delete(ctx, key)
	}
	runtime.ReadMemStats(&after)

	perUpload := (after.TotalAlloc - before.TotalAlloc) / uploads
	t.Logf("memoria reservada por subida: %d KB", perUpload>>10)
	if perUpload > 2<<20 {
		t.Errorf("cada subida de 30 KB reserva %d KB de memoria; se esperaba menos de 2 MB", perUpload>>10)
	}
}
