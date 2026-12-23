package i18n

import (
	"encoding/binary"
	"testing"
)

// TestCatalog builds a single entry in both byte orders. The translation
// retains its context marker, as in the German MC catalog.
func TestCatalog(t *testing.T) {
	old := messages
	defer func() { messages = old }()
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		key, value := "ButtonBar|Help", "ButtonBar|Hilfe"
		b := make([]byte, 44)
		for i, n := range []int{0x950412de, 0, 1, 28, 36, 0, 0, len(key), 44, len(value), 44 + len(key)} {
			order.PutUint32(b[i*4:], uint32(n))
		}
		b = append(b, key+value...)
		messages = catalog(b)
		if Text(key) != "Hilfe" || Text("sort|n") != "n" || Text("Unknown") != "Unknown" {
			t.Fatal(messages)
		}
		for i := range b {
			if len(catalog(b[:i])) != 0 {
				t.Fatalf("accepted incomplete catalog at %d", i)
			}
		}
	}
}
