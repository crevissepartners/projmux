package antigravity

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
)

// ACP media limits apply before base64 encoding. Bound the number of
// blocks too, so arbitrarily many tiny images cannot amplify the envelope.
const (
	MaxImages          = 64
	MaxImageBytes      = 20 << 20
	MaxTotalImageBytes = 30 << 20
	// Includes per-block base64 padding and the JSON object and delimiter.
	ImageFrameAllowance = 4*(MaxTotalImageBytes/3) + 128*MaxImages
)

var (
	ErrImagesUnsupported = errors.New("agy ACP session does not support image prompts")
	ErrImageLimit        = errors.New("agy prompt exceeds image count or size limit")
	ErrImageType         = errors.New("expected a PNG, JPEG, GIF or WebP image")
)

type imageBlock struct {
	Type string `json:"type"`
	MIME string `json:"mimeType"`
	Data []byte `json:"data"`
}

// imageBlocks returns the exact extra wire allowance. No part of the media
// budget can be spent on a larger text prompt or another RPC.
func imageBlocks(images [][]byte) ([]imageBlock, int, error) {
	if len(images) > MaxImages {
		return nil, 0, ErrImageLimit
	}
	blocks := make([]imageBlock, 0, len(images))
	var raw, wire int
	for _, data := range images {
		if len(data) > MaxImageBytes || len(data) > MaxTotalImageBytes-raw {
			return nil, 0, ErrImageLimit
		}
		raw += len(data)
		mime := http.DetectContentType(data)
		switch mime {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			return nil, 0, ErrImageType
		}
		block := imageBlock{"image", mime, []byte{}}
		empty, _ := json.Marshal(block)
		wire += 1 + len(empty) + base64.StdEncoding.EncodedLen(len(data))
		block.Data = data
		blocks = append(blocks, block)
	}
	return blocks, wire, nil
}

// ValidateImages checks the whole batch before opening an owner connection.
func ValidateImages(images [][]byte) error {
	_, _, err := imageBlocks(images)
	return err
}
