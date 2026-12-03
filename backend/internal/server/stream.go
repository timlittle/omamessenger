package server

import (
	"encoding/json"
	"io"

	"github.com/sourcegraph/jsonrpc2"
)

// stream.go gives the connection its own jsonrpc2.ObjectStream rather
// than jsonrpc2.NewPlainObjectStream's, so the encoder can turn off
// Go's default HTML escaping: this is a stdio pipe to our own helper,
// never a browser, so there is nothing to protect from "<", ">" or
// "&", and escaping them inflates each one sixfold (to "<" and
// the like), which is most of what pushed a large message's own line
// past what the UI could parse without stalling (see domain.EncodedSize,
// which budgets pages against this same setting).

// plainStream reads and writes plain JSON-RPC objects, one per line,
// with HTML escaping off.
type plainStream struct {
	rw  io.ReadWriteCloser
	dec *json.Decoder
	enc *json.Encoder
}

// newPlainStream returns an ObjectStream over rw with HTML escaping
// disabled on its encoder.
func newPlainStream(rw io.ReadWriteCloser) jsonrpc2.ObjectStream {
	enc := json.NewEncoder(rw)
	enc.SetEscapeHTML(false)

	return &plainStream{rw: rw, dec: json.NewDecoder(rw), enc: enc}
}

// ReadObject implements jsonrpc2.ObjectStream.
func (s *plainStream) ReadObject(v any) error {
	return s.dec.Decode(v)
}

// WriteObject implements jsonrpc2.ObjectStream.
func (s *plainStream) WriteObject(v any) error {
	return s.enc.Encode(v)
}

// Close implements jsonrpc2.ObjectStream.
func (s *plainStream) Close() error {
	return s.rw.Close()
}
