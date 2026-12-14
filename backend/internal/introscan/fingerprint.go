package introscan

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// the most of an episode's start fingerprinted, and the share of it: an intro sits in the
	// first quarter, and the credits (shared too) are left out
	maxScanSecs   = 600.0
	scanShare     = 0.25
	minScanSecs   = 120.0
	fingerprintTO = 3 * time.Minute
)

// command builds an ffmpeg/ffprobe command at the lowest CPU priority where nice exists, so a
// scan never slows a transcode down
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if nice, err := exec.LookPath("nice"); err == nil {
		return exec.CommandContext(ctx, nice, append([]string{"-n", "19", name}, args...)...)
	}
	return exec.CommandContext(ctx, name, args...)
}

/*
Function:	Available
Purpose:	whether this ffmpeg can fingerprint audio: built with Chromaprint (Debian's is, the
Windows "essentials" builds aren't)
*/
func Available() bool {
	out, err := exec.Command("ffmpeg", "-hide_banner", "-muxers").Output()
	return err == nil && bytes.Contains(out, []byte("chromaprint"))
}

/*
Function:	scanLength
Purpose:	how much of an episode's start to fingerprint: a quarter of it, between minScanSecs and
maxScanSecs. maxScanSecs when its length is unknown
*/
func scanLength(duration float64) float64 {
	if duration <= 0 {
		return maxScanSecs
	}
	return min(max(duration*scanShare, minScanSecs), maxScanSecs)
}

// the length of a file in seconds, 0 when ffprobe can't tell
func probeDuration(ctx context.Context, path string) float64 {
	out, err := command(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 0
	}
	d, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return d
}

/*
Function:	Fingerprint
Purpose:	the Chromaprint fingerprint of the start of an episode's first audio track, one point
per pointSecs
Params:
  - ctx: cancels the scan
  - path: the episode's file
*/
func Fingerprint(ctx context.Context, path string) ([]uint32, error) {
	ctx, cancel := context.WithTimeout(ctx, fingerprintTO)
	defer cancel()
	secs := scanLength(probeDuration(ctx, path))
	cmd := command(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin",
		"-t", strconv.FormatFloat(secs, 'f', 0, 64), "-i", path,
		"-map", "0:a:0", "-ac", "2", "-f", "chromaprint", "-fp_format", "raw", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseRaw(out), nil
}

// ffmpeg's raw fingerprint: little-endian 32-bit points
func parseRaw(raw []byte) []uint32 {
	out := make([]uint32, len(raw)/4)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	return out
}
