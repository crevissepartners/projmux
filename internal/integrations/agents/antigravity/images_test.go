package antigravity

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type promptWire struct{ bytes.Buffer }

func (*promptWire) Close() error { return nil }

func TestACPImagePrompt(t *testing.T) {
	wire := new(promptWire)
	c := NewACP(wire, 256)
	s := Session{ID: "abc"}
	images := [][]byte{[]byte("\x89PNG\r\n\x1a\n"), {255, 216, 255}, []byte("GIF89a"), []byte("RIFF1234WEBPVP8 ")}
	refuse := func(text string, data [][]byte, want error) {
		t.Helper()
		if err := c.Prompt(t.Context(), s, text, data, nil); !errors.Is(err, want) || wire.Len() != 0 || len(c.pending) != 0 {
			t.Fatalf("got %v with %d bytes and %d pending", err, wire.Len(), len(c.pending))
		}
	}
	refuse("test", images, ErrImagesUnsupported)
	s.Server.Capabilities.Prompt.Image = true
	refuse("test", [][]byte{images[0], []byte("not an image")}, ErrImageType)
	refuse("test", make([][]byte, MaxImages+1), ErrImageLimit)
	refuse(strings.Repeat("x", 256), images, errProtocol)
	if err := c.Prompt(t.Context(), s, "test", images, nil); err != nil {
		t.Fatal(err)
	}
	var req struct {
		Method string
		Params struct {
			SessionID string
			Prompt    []struct {
				Type, Text, MimeType string
				Data                 []byte
			}
		}
	}
	if err := json.Unmarshal(wire.Bytes(), &req); err != nil {
		t.Fatal(err)
	}
	blocks := req.Params.Prompt
	if req.Method != "session/prompt" || req.Params.SessionID != s.ID || len(blocks) != 5 || blocks[0].Type != "text" || blocks[0].Text != "test" {
		t.Fatal(req)
	}
	for i, mime := range []string{"image/png", "image/jpeg", "image/gif", "image/webp"} {
		got := blocks[i+1]
		if got.Type != "image" || got.MimeType != mime || !bytes.Equal(got.Data, images[i]) {
			t.Fatal(got)
		}
	}
}

func TestACPImageLimits(t *testing.T) {
	data := make([]byte, 20<<20+1)
	copy(data, "GIF89a")
	_, size, err := imageBlocks([][]byte{data[:20<<20], data[:10<<20]})
	if err != nil || size < 40<<20 || size > ImageFrameAllowance {
		t.Fatal(size, err)
	}
	for _, images := range [][][]byte{{data}, {data[:20<<20], data[:10<<20+1]}} {
		if _, _, err := imageBlocks(images); !errors.Is(err, ErrImageLimit) {
			t.Fatal(err)
		}
	}
}
