package library

import (
	"strings"
	"testing"
)

func TestParseXMP(t *testing.T) {
	big := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="4"/></rdf:RDF></x:xmpmeta>` +
		strings.Repeat(" ", _xmpMax)
	for _, c := range []struct {
		name, in string
		rating   int // -1 for NULL
		label    string
	}{
		{"attributes", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="3" xmp:Label="Vermelho"/>`, 3, "Vermelho"},
		{"elements", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/"><xmp:Rating>5</xmp:Rating><xmp:Label>Red</xmp:Label></rdf:Description>`, 5, "Red"},
		{"missing", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="x"/>`, -1, ""},
		{"rejected", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="-1"/>`, -1, ""},
		{"too many stars", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="6"/>`, -1, ""},
		{"zero", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="0"/>`, 0, ""},
		{"garbage", `not xml at all <<<`, -1, ""},
		{"not a number", `<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="abc"/>`, -1, ""},
		{"over the cap", big, -1, ""},
	} {
		r, l := parseXMP([]byte(c.in))
		got := -1
		if r != nil {
			got = *r
		}
		if got != c.rating || l != c.label {
			t.Errorf("%s: rating %d label %q, want %d %q", c.name, got, l, c.rating, c.label)
		}
	}
}

func TestKindOfSidecarsAreNotPresets(t *testing.T) {
	for key, want := range map[string]string{
		"_presets/Look.xmp":               "preset",
		"2026/2026-09_Serra/DSC00815.xmp": "other",
		"2026/2026-09_Serra/DSC00815.XMP": "other",
		"2026/2026-09_Serra/DSC00815.ARW": "photo",
		"_presets/Look.lrtemplate":        "preset",
	} {
		if got := kindOf(key); got != want {
			t.Errorf("kindOf(%q) = %q, want %q", key, got, want)
		}
	}
}
