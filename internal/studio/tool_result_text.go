package studio

import (
	"encoding/base64"
	"unicode/utf8"
)

// Tool receipts retain exact bytes. Common model content is text, so an invalid
// UTF-8 byte range uses an explicit, reversible representation instead of silent
// replacement or trimming. The receipt digest/size always describe original bytes.
func toolResultText(raw []byte) (output, encoding string) {
	if utf8.Valid(raw) {
		return string(raw), ""
	}
	return base64.StdEncoding.EncodeToString(raw), "base64"
}

func validateToolResultText(output, encoding string) error {
	switch encoding {
	case "":
		if len(output) > MaxToolSourceBytes || !utf8.ValidString(output) {
			return ErrConflict
		}
	case "base64":
		if len(output) > base64.StdEncoding.EncodedLen(MaxToolSourceBytes) {
			return ErrConflict
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(output)
		if err != nil || len(raw) > MaxToolSourceBytes || base64.StdEncoding.EncodeToString(raw) != output {
			return ErrConflict
		}
	default:
		return ErrConflict
	}
	return nil
}
