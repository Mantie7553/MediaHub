package lyrics

import (
	"reflect"
	"testing"
)

func TestParseLRC(t *testing.T) {
	text := "[ar:Someone]\n[offset:0]\n[00:12.50]First line\r\n[00:05.1] Opening\n[01:02.345][00:20.00]Chorus\n[00:30.00]\nno timestamp here\n"
	want := []Line{
		{5.1, "Opening"},
		{12.5, "First line"},
		{20, "Chorus"},
		{30, ""},
		{62.345, "Chorus"},
	}
	if got := ParseLRC(text); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseLRC = %#v, want %#v", got, want)
	}
}

func TestParseLRCWithoutFraction(t *testing.T) {
	want := []Line{{65, "Hello"}}
	if got := ParseLRC("[01:05]Hello"); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseLRC = %#v, want %#v", got, want)
	}
}

func TestIsLRC(t *testing.T) {
	cases := map[string]bool{
		"[00:01.00]a\n[00:02.00]b":   true,
		"just words\nmore words":     false,
		"[00:01.00]only one timed":   false,
		"[ar:Someone]\n[ti:Song]\nx": false,
	}
	for text, want := range cases {
		if got := IsLRC(text); got != want {
			t.Errorf("IsLRC(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestPlain(t *testing.T) {
	if got := Plain("[ar:x]\n[00:01.00]a\n[00:02.00]b\n"); got != "a\nb" {
		t.Errorf("Plain = %q", got)
	}
}
