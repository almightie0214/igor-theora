package main

import (
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
)

// brandIcons holds the i/t app icon from docs/brand/logo, one PNG per served size.
//
//go:embed brand/icon-*.png
var brandIcons embed.FS

func appIcon(size int) ([]byte, error) {
	data, err := brandIcons.ReadFile(fmt.Sprintf("brand/icon-%d.png", size))
	if err != nil {
		return nil, fmt.Errorf("app icon %dpx: %w", size, err)
	}
	return bytes.Clone(data), nil
}

func appICO() ([]byte, error) {
	data, err := appIcon(32)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 22)
	binary.LittleEndian.PutUint16(header[2:], 1)
	binary.LittleEndian.PutUint16(header[4:], 1)
	header[6], header[7] = 32, 32
	binary.LittleEndian.PutUint16(header[10:], 1)
	binary.LittleEndian.PutUint16(header[12:], 32)
	binary.LittleEndian.PutUint32(header[14:], uint32(len(data)))
	binary.LittleEndian.PutUint32(header[18:], uint32(len(header)))
	return append(header, data...), nil
}
