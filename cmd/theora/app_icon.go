package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

func appIcon(size int) ([]byte, error) {
	picture := image.NewNRGBA(image.Rect(0, 0, size, size))
	radius := size / 5
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := max(radius-x, 0, x-(size-1-radius))
			dy := max(radius-y, 0, y-(size-1-radius))
			if dx*dx+dy*dy <= radius*radius {
				picture.SetNRGBA(x, y, color.NRGBA{R: 0x5b, G: 0x5b, B: 0xd6, A: 255})
			}
			bar := x >= size/4 && x < size*3/4 && y >= size/4 && y < size*3/8
			stem := x >= size*7/16 && x < size*9/16 && y >= size/4 && y < size*3/4
			if bar || stem {
				picture.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	var output bytes.Buffer
	err := png.Encode(&output, picture)
	return output.Bytes(), err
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
