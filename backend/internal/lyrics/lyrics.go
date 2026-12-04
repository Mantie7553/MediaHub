// Package lyrics reads time-synced lyrics in the LRC format
package lyrics

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Line: one line of synced lyrics, At seconds into the track. An empty Text is a gap with no
// singing
type Line struct {
	At   float64 `json:"at"`
	Text string  `json:"text"`
}

// a timestamp at the start of a line: [mm:ss], [mm:ss.xx] or [mm:ss.xxx]
var timestamp = regexp.MustCompile(`^\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)

/*
Function:	ParseLRC
Purpose:	the timed lines of LRC lyrics in time order. A line can carry several timestamps (a
repeated chorus); lines without one, like the [ar:] and [offset:] tags, are left out
Params:
  - text: the LRC text
*/
func ParseLRC(text string) []Line {
	var lines []Line
	for _, raw := range strings.Split(text, "\n") {
		rest := strings.TrimSpace(raw)
		var times []float64
		for {
			m := timestamp.FindStringSubmatch(rest)
			if m == nil {
				break
			}
			times = append(times, seconds(m[1], m[2], m[3]))
			rest = strings.TrimSpace(rest[len(m[0]):])
		}
		for _, at := range times {
			lines = append(lines, Line{At: at, Text: rest})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].At < lines[j].At })
	return lines
}

func seconds(min, sec, frac string) float64 {
	m, _ := strconv.Atoi(min)
	s, _ := strconv.Atoi(sec)
	total := float64(m*60 + s)
	if frac != "" {
		f, _ := strconv.Atoi(frac)
		total += float64(f) / pow10(len(frac))
	}
	return total
}

func pow10(n int) float64 {
	p := 1.0
	for range n {
		p *= 10
	}
	return p
}

/*
Function:	IsLRC
Purpose:	whether lyrics are synced LRC rather than plain text. Some taggers save LRC in the
plain lyrics tag
Params:
  - text: the lyrics
*/
func IsLRC(text string) bool {
	timed := 0
	for _, raw := range strings.Split(text, "\n") {
		if timestamp.MatchString(strings.TrimSpace(raw)) {
			timed++
			if timed >= 2 {
				return true
			}
		}
	}
	return false
}

/*
Function:	Plain
Purpose:	synced lyrics as plain text, the timestamps and tags taken off
Params:
  - text: the LRC text
*/
func Plain(text string) string {
	var out []string
	for _, l := range ParseLRC(text) {
		out = append(out, l.Text)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
