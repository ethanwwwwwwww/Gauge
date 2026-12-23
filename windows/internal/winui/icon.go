//go:build windows

package winui

import (
	"encoding/binary"
	"math"
	"unsafe"
)

var (
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
)

// createStatusIcon generates a crisp 32x32 32-bit ARGB Windows HICON (colored badge with inner ring).
func createStatusIcon(r, g, b byte) uintptr {
	const size = 32
	const xorBytes = size * size * 4
	const andRowBytes = ((size + 31) / 32) * 4
	const andBytes = andRowBytes * size
	const headerSize = 40

	buf := make([]byte, headerSize+xorBytes+andBytes)

	// BITMAPINFOHEADER
	binary.LittleEndian.PutUint32(buf[0:4], headerSize)
	binary.LittleEndian.PutUint32(buf[4:8], size)
	binary.LittleEndian.PutUint32(buf[8:12], size*2) // XOR + AND height
	binary.LittleEndian.PutUint16(buf[12:14], 1)     // planes
	binary.LittleEndian.PutUint16(buf[14:16], 32)    // bitCount (BGRA)
	binary.LittleEndian.PutUint32(buf[16:20], 0)     // BI_RGB
	binary.LittleEndian.PutUint32(buf[20:24], xorBytes+andBytes)

	// Draw bottom-up 32x32 BGRA circle badge with crisp white spark/ring
	cx, cy := float64(size-1)/2.0, float64(size-1)/2.0
	outerR := 14.2
	ringOuter := 8.8
	ringInner := 5.6

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)

			var pr, pg, pb, pa byte
			if dist <= outerR+0.5 {
				// Anti-aliased outer edge
				alpha := 1.0
				if dist > outerR-0.5 {
					alpha = outerR + 0.5 - dist
					if alpha < 0 {
						alpha = 0
					}
					if alpha > 1 {
						alpha = 1
					}
				}
				// Inner white ring
				if dist >= ringInner && dist <= ringOuter {
					pr, pg, pb = 255, 255, 255
				} else {
					pr, pg, pb = r, g, b
				}
				pa = byte(math.Round(alpha * 255))
			}

			// DIB is bottom-up
			row := (size - 1 - y) * size * 4
			off := headerSize + row + x*4
			buf[off+0] = pb
			buf[off+1] = pg
			buf[off+2] = pr
			buf[off+3] = pa
		}
	}

	hIcon, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		1, // fIcon = TRUE
		0x00030000,
		size,
		size,
		0,
	)
	return hIcon
}

func destroyIcon(hIcon uintptr) {
	if hIcon != 0 {
		procDestroyIcon.Call(hIcon)
	}
}
