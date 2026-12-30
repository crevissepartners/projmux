package runtime

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"

	"github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const ImageTurnCapability = "image-input-v1"

// A non-JSON prefix also fails closed with a legacy owner. No valid prefix
// of a binary request can be mistaken for a text-only turn.
const imagePrefix = "\x00AGY1"

var errImageRoute = errors.New("image input requires an Antigravity process turn")

func ImageTurnAction(action string) bool {
	return action == "turn" || action == "user-deliver" || action == "user-steer"
}

func checkImageOwner(ctx context.Context, socket string, inode localipc.SocketIdentity, host metadata.ProcessIdentity, b processhost.Binding) error {
	var reply struct {
		Accepted    bool
		Observation struct {
			Binding processhost.Binding
			Actions []string
		}
	}
	if err := localipc.ReadOwnedJSON(ctx, socket, inode, host, struct{ Observe processhost.Binding }{b}, &reply); err != nil {
		return err
	}
	if !reply.Accepted || reply.Observation.Binding != b {
		return processhost.ErrStale
	}
	if !slices.Contains(reply.Observation.Actions, ImageTurnCapability) {
		return turnFailure("turn-provider-unsupported", errors.New("image input requires a current owner and an image-capable ACP session"))
	}
	return nil
}

// The envelope keeps its normal size limit. Length-delimited image bodies
// follow in order without base64 expansion or filesystem references.
func imageRequest(request processTurnEnvelope, images [][]byte) (io.Reader, error) {
	if err := antigravity.ValidateImages(images); err != nil {
		return nil, turnFailure("turn-invalid-input", err)
	}
	header, err := localipc.MarshalJSON(request)
	if err != nil {
		return nil, turnFailure(ProcessTurnInputTooLarge, err)
	}
	var prefix bytes.Buffer
	prefix.WriteString(imagePrefix)
	count := len(images)
	if count == 0 || count > antigravity.MaxImages {
		return nil, turnFailure("turn-invalid-input", antigravity.ErrImageLimit)
	}
	prefix.WriteByte(byte(count))
	for _, data := range images {
		size := len(data)
		if size == 0 || size > antigravity.MaxImageBytes {
			return nil, turnFailure("turn-invalid-input", antigravity.ErrImageLimit)
		}
		prefix.Write(binary.BigEndian.AppendUint32(nil, uint32(size)))
	}
	length := len(header)
	if length > localipc.MaxFrameBytes {
		return nil, turnFailure(ProcessTurnInputTooLarge, localipc.ErrFrameMalformed)
	}
	prefix.Write(binary.BigEndian.AppendUint32(nil, uint32(length)))
	prefix.Write(header)
	parts := []io.Reader{&prefix}
	for _, data := range images {
		parts = append(parts, bytes.NewReader(data))
	}
	return io.MultiReader(parts...), nil
}

// ReadImageTurn requires an exact half-close before admitting the envelope.
func ReadImageTurn(r io.Reader, request any) ([][]byte, error) {
	var prefix [len(imagePrefix) + 1]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil || string(prefix[:len(imagePrefix)]) != imagePrefix {
		return nil, localipc.ErrFrameMalformed
	}
	count := int(prefix[len(imagePrefix)])
	if count == 0 || count > antigravity.MaxImages {
		return nil, antigravity.ErrImageLimit
	}
	sizes := make([]uint32, count)
	if err := binary.Read(r, binary.BigEndian, sizes); err != nil {
		return nil, err
	}
	total := uint32(0)
	for _, size := range sizes {
		if size == 0 || size > antigravity.MaxImageBytes || size > antigravity.MaxTotalImageBytes-total {
			return nil, antigravity.ErrImageLimit
		}
		total += size
	}
	var length uint32
	if err := binary.Read(r, binary.BigEndian, &length); err != nil || length == 0 || length > localipc.MaxFrameBytes {
		return nil, localipc.ErrFrameMalformed
	}
	header := &io.LimitedReader{R: r, N: int64(length)}
	if err := localipc.ReadJSON(header, request); err != nil || header.N != 0 {
		return nil, localipc.ErrFrameMalformed
	}
	images := make([][]byte, count)
	for i, size := range sizes {
		images[i] = make([]byte, size)
		if _, err := io.ReadFull(r, images[i]); err != nil {
			return nil, err
		}
	}
	var one [1]byte
	if _, err := io.ReadFull(r, one[:]); err != io.EOF {
		return nil, localipc.ErrFrameMalformed
	}
	return images, antigravity.ValidateImages(images)
}
