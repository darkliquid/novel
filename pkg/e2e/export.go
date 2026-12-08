package e2e

import "context"

// Exported terminal recording constants and helpers shared with pkg/e2e/studiodemo.
const (
	TermCols = termCols
	TermRows = termRows
)

// RecordedFrame is a single captured terminal frame with hold duration.
type RecordedFrame struct {
	Lines    []string
	Duration float64
}

// PadClipANSI pads or clips an ANSI-styled line to width terminal columns.
func PadClipANSI(s string, width int) string {
	return padClipANSI(s, width)
}

// EncodeNamedMP4AndGIF rasterizes frames to <base>.mp4 and <base>.gif inside outDir.
func EncodeNamedMP4AndGIF(
	ctx context.Context,
	frames []RecordedFrame,
	outDir, base string,
) (string, string, error) {
	internal := make([]recordedFrame, len(frames))
	for i, fr := range frames {
		internal[i] = recordedFrame{lines: fr.Lines, duration: fr.Duration}
	}
	return encodeNamedMP4AndGIF(ctx, internal, outDir, base)
}
