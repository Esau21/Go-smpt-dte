// Package memory ajusta el uso de memoria de Go al contenedor donde corre.
package memory

import (
	"log"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// Dónde publica el sistema el límite de memoria del contenedor (cgroup v2 y v1).
var memoryLimitFiles = []string{
	"/sys/fs/cgroup/memory.max",
	"/sys/fs/cgroup/memory/memory.limit_in_bytes",
}

// containerMemory devuelve el límite de memoria del contenedor en bytes, o 0
// si no hay uno (o no se puede leer).
func containerMemory() int64 {
	for _, file := range memoryLimitFiles {
		content, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		limit, err := strconv.ParseInt(strings.TrimSpace(string(content)), 10, 64)
		// "max" (sin límite) no es un número; sin límite en cgroup v1 es un
		// valor enorme.
		if err != nil || limit <= 0 || limit > 1<<40 {
			continue
		}
		return limit
	}
	return 0
}

// Limit le dice a Go cuánta memoria tiene el contenedor. Sin esto, Go
// no la conoce y deja crecer la memoria hasta que el sistema mata el
// proceso; con el límite, libera antes de llegar ahí. Se usa el 80 % del
// contenedor para dejar margen a lo que Go no cuenta.
//
// Si GOMEMLIMIT está definido, Go ya lo aplicó y aquí no se toca.
func Limit() {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	total := containerMemory()
	if total == 0 {
		return
	}
	limit := total / 10 * 8
	debug.SetMemoryLimit(limit)
	log.Printf("Memory limit: %d MiB of %d MiB", limit>>20, total>>20)
}
