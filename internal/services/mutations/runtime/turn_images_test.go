package runtime

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestImageTurnFraming(t *testing.T) {
	req := processTurnEnvelope{Foreground: &processTurnRequest{Action: "turn", Prompt: "exact\ntext"}}
	images := [][]byte{append([]byte("GIF89a"), make([]byte, 70000)...), {255, 216, 255, 0, 10}}
	r, err := imageRequest(req, images)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	var got processTurnEnvelope
	if err := localipc.ReadJSON(bytes.NewReader(raw), &got); err == nil {
		t.Fatal("legacy request accepted")
	}
	data, err := ReadImageTurn(bytes.NewReader(raw), &got)
	if err != nil || !reflect.DeepEqual(data, images) || !reflect.DeepEqual(req, got) {
		t.Fatal("bad round trip", err)
	}
	for _, bad := range [][]byte{raw[:1], raw[:10], raw[:len(raw)-1], append(bytes.Clone(raw), 1)} {
		if _, err := ReadImageTurn(bytes.NewReader(bad), &got); err == nil {
			t.Fatal("bad length accepted")
		}
	}
	for _, offset := range []int{len(imagePrefix) + 1, len(imagePrefix) + 9} {
		bad := bytes.Clone(raw)
		binary.BigEndian.PutUint32(bad[offset:], 0xffffffff)
		if _, err := ReadImageTurn(bytes.NewReader(bad), &got); err == nil {
			t.Fatal("oversize accepted")
		}
	}
	req.Foreground.Prompt = strings.Repeat("a", localipc.MaxFrameBytes)
	if _, err := imageRequest(req, images); err == nil {
		t.Fatal("oversized header")
	}
}

func TestImageTurnOldOwner(t *testing.T) {
	// CI's TMPDIR may already exceed the Unix socket path limit.
	root, err := os.MkdirTemp("/tmp", "pmx-image-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	path := root + "/i"
	listener, err := localipc.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	b := processhost.Binding{Agent: "target"}
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Unix.AcceptUnix()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		var request struct {
			Observe    processhost.Binding
			Foreground *processTurnRequest
		}
		if localipc.ReadJSON(conn, &request) != nil || request.Observe != b || request.Foreground != nil {
			done <- errors.New("expected observation only")
			return
		}
		done <- localipc.WriteJSON(conn, map[string]any{"Accepted": true, "Observation": map[string]any{"Binding": b, "Actions": []string{"turn"}}})
	}()
	err = checkImageOwner(t.Context(), path, listener.Identity(), host, b)
	var failure *TurnFailure
	if !errors.As(err, &failure) || failure.Code != "turn-provider-unsupported" {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
