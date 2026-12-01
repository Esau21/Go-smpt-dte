package mail_imap

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/net/html/charset"
)

var (
	errNotFound = errors.New("message not found")
	errBadPage  = errors.New("invalid page token")
	errTooLarge = errors.New("message too large")
)

const (
	// structureBatch es cuántas estructuras de correo se piden de una vez
	// cuando hay que filtrar por adjuntos, y maxScan cuántos correos se
	// revisan como mucho por página (lo que falte sigue en la próxima).
	structureBatch = 200
	maxScan        = 1000
)

// query es una búsqueda del front (sintaxis de Gmail) traducida a IMAP. Lo
// que IMAP no sabe buscar —el nombre de un adjunto— se filtra después
// mirando la estructura de cada correo.
type query struct {
	criteria imap.SearchCriteria
	// files son las extensiones de adjunto exigidas ("json", "pdf"); ""
	// significa "cualquier adjunto".
	files []string
}

var queryToken = regexp.MustCompile(`(\w+):\(([^)]*)\)|(\w+):(\S+)|(\S+)`)

func parseDate(value string) (time.Time, bool) {
	t, err := time.Parse("2006/01/02", strings.ReplaceAll(value, "-", "/"))
	return t, err == nil
}

// parseQuery traduce la búsqueda que arma el front. Por ejemplo:
//
//	from:(siman) filename:json after:2026/11/01
//	→ FROM "siman" SINCE 1-Nov-2026, y que traiga un .json adjunto
func parseQuery(q string, now time.Time) query {
	var out query
	c := &out.criteria
	clean := strings.NewReplacer(`"`, "", `\`, "")

	for _, m := range queryToken.FindAllStringSubmatch(q, -1) {
		key, value := m[1], m[2]
		if key == "" {
			key, value = m[3], m[4]
		}
		value = clean.Replace(value)

		switch strings.ToLower(key) {
		case "":
			if word := clean.Replace(m[5]); word != "" {
				c.Text = append(c.Text, word)
			}
		case "filename":
			out.files = append(out.files, strings.TrimPrefix(strings.ToLower(value), "."))
		case "has":
			if value == "attachment" {
				out.files = append(out.files, "")
			}
		case "from", "subject":
			for _, word := range strings.Fields(value) {
				c.Header = append(c.Header, imap.SearchCriteriaHeaderField{Key: key, Value: word})
			}
		case "after":
			if t, ok := parseDate(value); ok {
				c.Since = t
			}
		case "before":
			if t, ok := parseDate(value); ok {
				c.Before = t
			}
		case "newer_than":
			if days, err := strconv.Atoi(strings.TrimSuffix(value, "d")); err == nil {
				c.Since = now.AddDate(0, 0, -days)
			}
		default:
			if value != "" {
				c.Text = append(c.Text, value)
			}
		}
	}
	return out
}

/* ---------- adjuntos según la estructura del correo ---------- */

type attachment struct {
	part     []int
	name     string
	encoding string
	size     uint32
}

var wordDecoder = &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}

// attachments lista las partes del correo que traen nombre de archivo.
func attachments(bs imap.BodyStructure) []attachment {
	var out []attachment
	if bs == nil {
		return out
	}
	bs.Walk(func(part []int, node imap.BodyStructure) bool {
		single, ok := node.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		name := single.Filename()
		if decoded, err := wordDecoder.DecodeHeader(name); err == nil {
			name = decoded
		}
		if name != "" {
			out = append(out, attachment{
				part:     slices.Clone(part),
				name:     name,
				encoding: strings.ToLower(single.Encoding),
				size:     single.Size,
			})
		}
		return true
	})
	return out
}

func (a attachment) is(extension string) bool {
	return extension == "" || strings.EqualFold(path.Ext(a.name), "."+extension)
}

// matches dice si el correo trae todos los adjuntos que pide la búsqueda.
func (q query) matches(bs imap.BodyStructure) bool {
	found := attachments(bs)
	for _, want := range q.files {
		if !slices.ContainsFunc(found, func(a attachment) bool { return a.is(want) }) {
			return false
		}
	}
	return true
}

// decode quita la codificación de transporte de una parte (base64, etc.).
func decode(content []byte, encoding string) ([]byte, error) {
	switch encoding {
	case "base64":
		// Se quitan los saltos de línea y el relleno, que no todos ponen bien.
		clean := strings.Join(strings.Fields(string(content)), "")
		return base64.RawStdEncoding.DecodeString(strings.TrimRight(clean, "="))
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(bytes.NewReader(content)))
	}
	return content, nil
}

/* ---------- identificadores y páginas ---------- */

// Un correo se identifica con "UIDVALIDITY.UID": si el servidor renumera la
// bandeja, los identificadores viejos dejan de valer en vez de apuntar a
// otro correo.
func messageID(validity uint32, uid imap.UID) string {
	return fmt.Sprintf("%d.%d", validity, uid)
}

func parseID(id string) (uint32, imap.UID, bool) {
	a, b, ok := strings.Cut(id, ".")
	if !ok {
		return 0, 0, false
	}
	validity, err1 := strconv.ParseUint(a, 10, 32)
	uid, err2 := strconv.ParseUint(b, 10, 32)
	if err1 != nil || err2 != nil || uid == 0 {
		return 0, 0, false
	}
	return uint32(validity), imap.UID(uid), true
}

// uidOf devuelve el UID de un identificador de esta bandeja.
func (cn *conn) uidOf(id string) (imap.UID, error) {
	validity, uid, ok := parseID(id)
	if !ok || validity != cn.validity {
		return 0, errNotFound
	}
	return uid, nil
}

// page devuelve hasta limit correos que cumplen la búsqueda, del más nuevo
// al más viejo, y desde dónde seguir ("" si no hay más).
//
// La página siguiente es "UIDVALIDITY.UID": se sigue con los correos de UID
// menor que ese.
func (cn *conn) page(q query, token string, limit int) ([]imap.UID, string, error) {
	criteria := q.criteria
	if token != "" {
		below, err := cn.uidOf(token)
		if err != nil {
			return nil, "", errBadPage
		}
		if below <= 1 {
			return nil, "", nil
		}
		criteria.UID = append(slices.Clone(criteria.UID), imap.UIDSet{{Start: 1, Stop: below - 1}})
	}

	data, err := cn.c.UIDSearch(&criteria, nil).Wait()
	if err != nil {
		return nil, "", err
	}
	all := data.AllUIDs()
	slices.SortFunc(all, func(a, b imap.UID) int { return cmp.Compare(b, a) })

	next := func(last imap.UID) string { return messageID(cn.validity, last) }

	if len(q.files) == 0 {
		if len(all) > limit {
			return all[:limit], next(all[limit-1]), nil
		}
		return all, "", nil
	}

	// Hay que mirar los adjuntos: se piden las estructuras por tandas.
	var found []imap.UID
	for start := 0; start < len(all); start += structureBatch {
		chunk := all[start:min(start+structureBatch, len(all))]
		structures, err := cn.structures(chunk)
		if err != nil {
			return nil, "", err
		}
		for i, uid := range chunk {
			if !q.matches(structures[uid]) {
				continue
			}
			found = append(found, uid)
			if len(found) == limit {
				if start+i == len(all)-1 {
					return found, "", nil
				}
				return found, next(uid), nil
			}
		}
		end := start + len(chunk)
		if end >= maxScan && end < len(all) {
			return found, next(chunk[len(chunk)-1]), nil
		}
	}
	return found, "", nil
}

func (cn *conn) structures(uids []imap.UID) (map[imap.UID]imap.BodyStructure, error) {
	messages, err := cn.c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{
		UID:           true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return nil, err
	}
	out := make(map[imap.UID]imap.BodyStructure, len(messages))
	for _, m := range messages {
		out[m.UID] = m.BodyStructure
	}
	return out, nil
}

// fetchOne pide datos de un solo correo; errNotFound si ya no existe.
func (cn *conn) fetchOne(uid imap.UID, options *imap.FetchOptions) (*imapclient.FetchMessageBuffer, error) {
	options.UID = true
	messages, err := cn.c.Fetch(imap.UIDSetNum(uid), options).Collect()
	if err != nil {
		return nil, err
	}
	for _, m := range messages {
		if m.UID == uid {
			return m, nil
		}
	}
	return nil, errNotFound
}

// formatAddress arma "Nombre <correo>", como lo muestra Gmail.
func formatAddress(list []imap.Address) string {
	if len(list) == 0 {
		return ""
	}
	a := &list[0]
	address := a.Addr()
	if a.Name == "" || a.Name == address {
		return address
	}
	return a.Name + " <" + address + ">"
}
