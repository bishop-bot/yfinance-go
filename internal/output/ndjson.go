package output

import (
	"bytes"
	"encoding/json"
	"io"
	"sync"

	"github.com/bishop-bot/yfinance-go/internal/yahoo"
)

// NDJSON serializes one TickerResult per line to the underlying writer.
// Writes are mutex-guarded so concurrent producers can safely share a single
// instance.
type NDJSON struct {
	mu sync.Mutex
	w  io.Writer
}

func NewNDJSON(w io.Writer) *NDJSON {
	return &NDJSON{w: w}
}

func (n *NDJSON) Write(r *yahoo.TickerResult) error {
	// Encode to a buffer first so a single io.Writer.Write call carries the
	// full line — that's what makes interleaved concurrent writes safe.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return err
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	_, err := n.w.Write(buf.Bytes())
	return err
}
