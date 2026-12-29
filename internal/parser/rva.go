package parser

import (
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"

	sitter "github.com/smacker/go-tree-sitter"
)

func parseTrailingRVARanges(node *sitter.Node, source []byte) []memorypack.RVARange {
	start := int(node.EndByte())
	if start < 0 || start >= len(source) {
		return nil
	}
	end := start
	for end < len(source) && source[end] != '\n' && source[end] != '\r' {
		end++
	}
	rest := strings.TrimSpace(string(source[start:end]))
	if !strings.HasPrefix(rest, "//") {
		return nil
	}
	comment := strings.TrimSpace(strings.TrimPrefix(rest, "//"))
	if comment == "" {
		return nil
	}
	tokens := strings.Fields(comment)
	if len(tokens) == 0 {
		return nil
	}
	ranges := make([]memorypack.RVARange, 0, len(tokens))
	for _, tok := range tokens {
		r, ok := parseRVARangeToken(tok)
		if !ok {
			return nil
		}
		ranges = append(ranges, r)
	}
	return ranges
}

func parseRVARangeToken(tok string) (memorypack.RVARange, bool) {
	rawStart, rawEnd, ok := strings.Cut(tok, "-")
	if !ok || strings.Contains(rawEnd, "-") {
		return memorypack.RVARange{}, false
	}
	s, ok := parseHexAddress(rawStart)
	if !ok {
		return memorypack.RVARange{}, false
	}
	e, ok := parseHexAddress(rawEnd)
	if !ok {
		return memorypack.RVARange{}, false
	}
	if s == 0 || e <= s {
		return memorypack.RVARange{}, false
	}
	return memorypack.RVARange{Start: s, End: e}, true
}

func parseHexAddress(s string) (uint64, bool) {
	if len(s) < 3 || s[0] != '0' || (s[1] != 'x' && s[1] != 'X') {
		return 0, false
	}
	v, err := strconv.ParseUint(s[2:], 16, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
