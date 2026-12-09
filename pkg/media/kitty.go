package media

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"strings"

	"golang.org/x/image/draw"
)

// Official Kitty row/column diacritics (indices 0..99) from Kitty graphics protocol spec.
var kittyDiacritics = [100]rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F, 0x0346, 0x034A,
	0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357, 0x035B, 0x0363, 0x0364, 0x0365,
	0x0366, 0x0367, 0x0368, 0x0369, 0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F,
	0x0483, 0x0484, 0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1, 0x05A8, 0x05A9,
	0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611, 0x0612, 0x0613, 0x0614, 0x0615,
	0x0616, 0x0617, 0x0657, 0x0658, 0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6,
	0x06D7, 0x06D8, 0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2,
	0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733, 0x0735, 0x0736,
	0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743, 0x0745, 0x0747, 0x0749, 0x074A,
}

// SupportsKittyGraphics reports whether the current terminal supports the Kitty graphics protocol.
func SupportsKittyGraphics() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OPENUI_IMAGE_MODE"))) {
	case "halfblock", "ansi":
		return false
	case "kitty":
		return true
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	if strings.Contains(strings.ToLower(os.Getenv("TERM")), "kitty") {
		return true
	}
	if os.Getenv("GHOSTTY_RESOURCES_DIR") != "" || strings.EqualFold(os.Getenv("TERM_PROGRAM"), "ghostty") {
		return true
	}
	return false
}

// FitCellDimensions computes aspect-ratio-preserving terminal cell dimensions (assuming ~1:2 cell aspect).
func FitCellDimensions(srcW, srcH, maxCols, maxRows int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return maxCols, maxRows
	}
	cols := maxCols
	rows := int(math.Round(float64(cols) * (float64(srcH) / float64(srcW)) * 0.5))
	if rows > maxRows {
		rows = maxRows
		cols = int(math.Round(float64(rows) * (float64(srcW) / float64(srcH)) * 2.0))
	}
	if cols < 4 {
		cols = 4
	}
	if cols > maxCols {
		cols = maxCols
	}
	if rows < 2 {
		rows = 2
	}
	if rows > maxRows {
		rows = maxRows
	}
	return cols, rows
}

// KittyPlaceholderGrid builds a cols x rows grid of U+10EEEE Unicode placeholder cells for imageID.
func KittyPlaceholderGrid(imageID uint32, cols, rows int) string {
	if cols > len(kittyDiacritics) {
		cols = len(kittyDiacritics)
	}
	if rows > len(kittyDiacritics) {
		rows = len(kittyDiacritics)
	}
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	rByte := (imageID >> 16) & 0xff
	gByte := (imageID >> 8) & 0xff
	bByte := imageID & 0xff
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", rByte, gByte, bByte)

	var out strings.Builder
	out.Grow(rows * (cols*10 + 24))
	for r := 0; r < rows; r++ {
		if r > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(fg)
		rd := kittyDiacritics[r]
		for c := 0; c < cols; c++ {
			out.WriteRune(0x10EEEE)
			out.WriteRune(rd)
			out.WriteRune(kittyDiacritics[c])
		}
		out.WriteString("\x1b[39m")
	}
	return out.String()
}

// EncodeKittyUpload encodes img as a chunked Kitty graphics virtual placement command (a=T,U=1,q=2).
func EncodeKittyUpload(img image.Image, imageID uint32, cols, rows int) string {
	if img == nil {
		return ""
	}
	bounds := img.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return ""
	}

	// Cap pixel dimensions to crisp Retina target (~20px/col x 40px/row, max 720px) for fast transfer.
	maxPxW := minInt(720, maxInt(160, cols*20))
	maxPxH := minInt(720, maxInt(160, rows*40))
	scaled := img
	if srcW > maxPxW || srcH > maxPxH {
		tw := maxPxW
		th := int(math.Round(float64(srcH) * (float64(tw) / float64(srcW))))
		if th > maxPxH {
			th = maxPxH
			tw = int(math.Round(float64(srcW) * (float64(th) / float64(srcH))))
		}
		if tw < 2 {
			tw = 2
		}
		if th < 2 {
			th = 2
		}
		dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
		scaled = dst
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, scaled); err != nil {
		return ""
	}
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	const chunkSize = 4096
	var out strings.Builder
	for i := 0; i < len(b64); i += chunkSize {
		end := i + chunkSize
		more := 1
		if end >= len(b64) {
			end = len(b64)
			more = 0
		}
		chunk := b64[i:end]
		if i == 0 {
			fmt.Fprintf(&out, "\x1b_Ga=T,U=1,i=%d,f=100,c=%d,r=%d,q=2,m=%d;%s\x1b\\",
				imageID, cols, rows, more, chunk)
		} else {
			fmt.Fprintf(&out, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	return out.String()
}

// KittyCleanupSequence removes all Kitty graphics placements/images cleanly on exit.
func KittyCleanupSequence() string {
	return "\x1b_Ga=d,d=a,q=2\x1b\\"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
