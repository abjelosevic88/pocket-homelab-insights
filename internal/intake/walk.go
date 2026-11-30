// Package intake reads an app's export as a stream and keeps only the fields
// an adapter declares. Nothing is loaded whole: the export is walked token
// by token, the elements an adapter asked for are decoded one at a time into
// small structs, and every other value is skipped. A hard size cap stops the
// pull; a cut-short export is never published.
//
// Walking also inspects what actually crossed the link (Inspector): every
// field path seen, how often and how long, and anything that looks like file
// contents or a message body. That report is how stage 0 checks that an
// app's export carries no forbidden content.
package intake

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// ErrTooBig means the export passed the size cap; the pull is cut short.
var ErrTooBig = errors.New("the export is bigger than the size cap")

// capReader counts bytes and fails past max.
type capReader struct {
	r   io.Reader
	n   int64
	max int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.n > c.max {
		return 0, ErrTooBig
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.n > c.max {
		return n, ErrTooBig
	}
	return n, err
}

// Handler receives one element at a registered path, as raw JSON.
type Handler func(raw json.RawMessage) error

// Walker streams one export.
type Walker struct {
	// Handlers by path: "format", "vehicles[]", "vehicles[].records[]".
	Handlers map[string]Handler
	Inspect  *Inspector
	// Bytes read so far.
	Bytes int64
}

// Walk reads r to the end (at most max bytes). The document must be one
// JSON value followed by nothing but whitespace, else it is incomplete.
func (w *Walker) Walk(r io.Reader, max int64) error {
	cr := &capReader{r: r, max: max}
	dec := json.NewDecoder(cr)
	dec.UseNumber()
	err := w.value(dec, "")
	w.Bytes = cr.n
	if err != nil {
		if errors.Is(err, ErrTooBig) {
			return ErrTooBig
		}
		return err
	}
	// nothing but whitespace may follow
	if _, err := dec.Token(); err != io.EOF {
		if errors.Is(err, ErrTooBig) {
			return ErrTooBig
		}
		return errors.New("the export has data after its end")
	}
	w.Bytes = cr.n
	return nil
}

func (w *Walker) value(dec *json.Decoder, path string) error {
	if h, ok := w.Handlers[path]; ok {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return incomplete(err)
		}
		if w.Inspect != nil {
			if err := w.Inspect.Raw(path, raw); err != nil {
				return err
			}
		}
		return h(raw)
	}
	tok, err := dec.Token()
	if err != nil {
		return incomplete(err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return incomplete(err)
				}
				key, _ := kt.(string)
				child := key
				if path != "" {
					child = path + "." + key
				}
				if err := w.value(dec, child); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil { // '}'
				return incomplete(err)
			}
			w.Inspect.see(path, "object", 0)
		case '[':
			for dec.More() {
				if err := w.value(dec, path+"[]"); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil { // ']'
				return incomplete(err)
			}
			w.Inspect.see(path, "array", 0)
		}
	case string:
		w.Inspect.str(path, t)
	case json.Number:
		w.Inspect.see(path, "number", 0)
	case bool:
		w.Inspect.see(path, "bool", 0)
	case nil:
		w.Inspect.see(path, "null", 0)
	}
	return nil
}

func incomplete(err error) error {
	if errors.Is(err, ErrTooBig) {
		return ErrTooBig
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("the export ended early (cut off in transfer)")
	}
	return fmt.Errorf("the export is not valid JSON: %w", err)
}

// Raw walks an already decoded element for the inspector.
func (in *Inspector) Raw(path string, raw json.RawMessage) error {
	if in == nil {
		return nil
	}
	w := &Walker{Inspect: in}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return w.value(dec, path)
}
