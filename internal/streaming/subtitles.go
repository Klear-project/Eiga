package streaming

import (
	"bufio"
	"bytes"
	"io"
	"regexp"
	"strings"
)

var srtTimestampLineRe = regexp.MustCompile(`^\d{2}:\d{2}:\d{2},\d{3}\s+-->\s+\d{2}:\d{2}:\d{2},\d{3}`)
var srtIndexLineRe = regexp.MustCompile(`^\d+$`)

// ConvertSRTtoWebVTT converts an SRT subtitle stream into WebVTT format.
func ConvertSRTtoWebVTT(r io.Reader, w io.Writer) error {
	if _, err := io.WriteString(w, "WEBVTT\n\n"); err != nil {
		return err
	}

	br := bufio.NewReader(r)
	// Strip UTF-8 BOM if present.
	if bom, err := br.Peek(3); err == nil && bytes.Equal(bom, []byte{0xEF, 0xBB, 0xBF}) {
		_, _ = br.Discard(3)
	}

	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	atCueStart := true
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")

		if line == "" {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
			atCueStart = true
			continue
		}

		// Skip SRT numeric sequence index at the start of a cue block.
		if atCueStart && srtIndexLineRe.MatchString(strings.TrimSpace(line)) {
			atCueStart = false
			continue
		}
		atCueStart = false

		if srtTimestampLineRe.MatchString(line) || (strings.Contains(line, "-->") && strings.Contains(line, ",")) {
			parts := strings.SplitN(line, "-->", 2)
			if len(parts) == 2 {
				left := strings.ReplaceAll(parts[0], ",", ".")
				// Only replace commas in the end timestamp, preserving any WebVTT cue settings after it.
				rightFields := strings.SplitN(strings.TrimLeft(parts[1], " \t"), " ", 2)
				rightTS := strings.ReplaceAll(rightFields[0], ",", ".")
				if len(rightFields) == 2 {
					line = strings.TrimSpace(left) + " --> " + rightTS + " " + rightFields[1]
				} else {
					line = strings.TrimSpace(left) + " --> " + rightTS
				}
			}
		}

		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return err
		}
	}

	return scanner.Err()
}
