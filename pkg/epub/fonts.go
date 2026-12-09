package epub

// Text the PDF library leaves undecoded. For a font whose /Encoding has
// /Differences it ignores the base encoding and AGL ligature names, so
// "identi\x1fcação" (f_i) and "\x93aspas\x94" (WinAnsi quotes) come out as
// control codes. Those codes are never real text, so repairing them is safe.
import (
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
)

// winAnsiHigh is WinAnsiEncoding (cp1252) from 0x80 to 0x9F.
var winAnsiHigh = map[rune]string{
	0x80: "€", 0x82: "‚", 0x83: "ƒ", 0x84: "„", 0x85: "…", 0x86: "†", 0x87: "‡", 0x88: "ˆ",
	0x89: "‰", 0x8A: "Š", 0x8B: "‹", 0x8C: "Œ", 0x8E: "Ž", 0x91: "‘", 0x92: "’", 0x93: "“",
	0x94: "”", 0x95: "•", 0x96: "–", 0x97: "—", 0x98: "˜", 0x99: "™", 0x9A: "š", 0x9B: "›",
	0x9C: "œ", 0x9E: "ž", 0x9F: "Ÿ",
}

var glyphNames = map[string]string{
	"fi": "fi", "fl": "fl", "ff": "ff", "ffi": "ffi", "ffl": "ffl", "hyphen": "-", "endash": "–", "emdash": "—",
	"quoteleft": "‘", "quoteright": "’", "quotedblleft": "“", "quotedblright": "”", "bullet": "•", "space": " ",
}

// ligatures spells out presentation forms, so words match and hyphens join.
var ligatures = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st")

// glyphText resolves an Adobe glyph name: "f_i", "T_h", "uni2010", "a".
func glyphText(name string) string {
	if s, ok := glyphNames[name]; ok {
		return s
	}
	if strings.Contains(name, "_") {
		var b strings.Builder
		for _, part := range strings.Split(name, "_") {
			s := glyphText(part)
			if s == "" {
				return ""
			}
			b.WriteString(s)
		}
		return b.String()
	}
	if len(name) == 7 && strings.HasPrefix(name, "uni") {
		if n, err := strconv.ParseUint(name[3:], 16, 32); err == nil {
			return string(rune(n))
		}
	}
	if len(name) == 1 && (name[0] >= 'a' && name[0] <= 'z' || name[0] >= 'A' && name[0] <= 'Z') {
		return name
	}
	return ""
}

func undecodable(code rune) bool { return code < 0x20 || code >= 0x7F && code <= 0x9F }

// fontRepairs maps, per font of the page, undecoded codes to their text,
// and lists the fonts whose text cannot be decoded at all.
func fontRepairs(page pdf.Page) (repairs map[string]map[rune]string, unreadable map[string]bool) {
	repairs, unreadable = map[string]map[rune]string{}, map[string]bool{}
	readable := map[string]bool{}
	for _, key := range page.Fonts() {
		font := page.Font(key)
		// Text.Font carries the name without the subset tag "ABCDEF+".
		name := font.BaseFont()
		name = name[strings.Index(name, "+")+1:]
		enc := font.V.Key("Encoding")
		// An Identity font without /ToUnicode yields glyph ids, not text.
		if strings.HasPrefix(enc.Name(), "Identity") && font.V.Key("ToUnicode").Kind() != pdf.Stream {
			unreadable[name] = true
			continue
		}
		readable[name] = true
		if enc.Kind() != pdf.Dict {
			continue
		}
		fix := map[rune]string{}
		if enc.Key("BaseEncoding").Name() == "WinAnsiEncoding" {
			for code, s := range winAnsiHigh {
				fix[code] = s
			}
		}
		diffs, code := enc.Key("Differences"), rune(-1)
		for i := 0; i < diffs.Len(); i++ {
			switch v := diffs.Index(i); v.Kind() {
			case pdf.Integer:
				code = rune(v.Int64())
			case pdf.Name:
				if s := glyphText(v.Name()); s != "" && undecodable(code) {
					fix[code] = s
				}
				code++
			}
		}
		// Two subsets of one font share its name: a code they disagree on is
		// left alone.
		seen := repairs[name]
		if seen == nil {
			repairs[name] = fix
			continue
		}
		for code, s := range fix {
			if other, ok := seen[code]; ok && other != s {
				seen[code] = ""
			} else if !ok {
				seen[code] = s
			}
		}
	}
	// A readable font may share the name of an unreadable one: keep its text.
	for name := range readable {
		delete(unreadable, name)
	}
	return repairs, unreadable
}

// repairText applies fontRepairs to the glyphs of a page.
func repairText(glyphs []pdf.Text, repairs map[string]map[rune]string, unreadable map[string]bool) {
	for i, g := range glyphs {
		if unreadable[g.Font] {
			glyphs[i].S = ""
			continue
		}
		if fix := repairs[g.Font]; len(fix) > 0 {
			var b strings.Builder
			for _, r := range g.S {
				if s := fix[r]; s != "" && undecodable(r) {
					b.WriteString(s)
				} else {
					b.WriteRune(r)
				}
			}
			g.S = b.String()
		}
		glyphs[i].S = ligatures.Replace(g.S)
	}
}
