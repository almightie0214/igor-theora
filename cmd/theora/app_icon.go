package main

import (
	"embed"
	"encoding/binary"
	"fmt"
)

// brandIcons holds the i/t app icon from docs/brand/logo, one PNG per served size.
// Small sizes are drawn with heavier strokes, so each size is its own file rather than a resize.
//
//go:embed brand/icon-*.png
var brandIcons embed.FS

// appIconSizes are the embedded sizes, smallest first.
var appIconSizes = []int{16, 20, 24, 30, 32, 36, 40, 48, 64, 180, 192, 256, 512}

// appICOSizes cover the shortcut and taskbar sizes Windows uses at 100% to 200% scale,
// so it picks an exact size instead of shrinking a nearby one.
var appICOSizes = []int{16, 20, 24, 30, 32, 36, 40, 48, 64, 256}

func appIcon(size int) ([]byte, error) {
	return brandIcons.ReadFile(fmt.Sprintf("brand/icon-%d.png", size))
}

func appICO() ([]byte, error) {
	header := make([]byte, 6+16*len(appICOSizes))
	binary.LittleEndian.PutUint16(header[2:], 1)
	binary.LittleEndian.PutUint16(header[4:], uint16(len(appICOSizes)))
	var images []byte
	for i, size := range appICOSizes {
		data, err := appIcon(size)
		if err != nil {
			return nil, err
		}
		entry := header[6+16*i:]
		entry[0], entry[1] = byte(size%256), byte(size%256) // 0 means 256
		binary.LittleEndian.PutUint16(entry[4:], 1)
		binary.LittleEndian.PutUint16(entry[6:], 32)
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(data)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(header)+len(images)))
		images = append(images, data...)
	}
	return append(header, images...), nil
}
