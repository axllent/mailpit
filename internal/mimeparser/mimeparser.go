// Package mimeparser provides the message parser used by Mailpit, which parses with enmime.
//
// Go's mime.ParseMediaType silently drops RFC 2231 extended parameters (such as
// filename*=iso-8859-1”Cl%E9a.pdf) unless their charset is utf-8 or us-ascii. This package
// restores those parameters (preferring them over any plain or partial value) so attachments with such file names are not lost.
package mimeparser

import (
	"bytes"
	"io"
	"maps"
	"mime"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jhillyerd/enmime/v2"
	"github.com/jhillyerd/enmime/v2/mediatype"
	"golang.org/x/text/encoding/ianaindex"
)

// MaxBoundaries is the most different multipart boundaries of a message which are parsed as multipart. A
// multipart part inside another is read through the boundary reader of each part around it, so the time a
// message takes to parse is its size times how deeply its parts are nested (a 10 MB message nested 480 deep
// took 57 seconds), and the ID of a part is as long as its depth. A part can only be nested in one with a
// different boundary (one with the same boundary as a part around it can not have parts of its own), so this
// also limits how deep they are. Real messages have up to about three.
const MaxBoundaries = 10

const (
	// maxTolerantLength is the longest media type which is parsed with enmime's tolerant parser. The time that
	// takes grows with the square of the length, both for encoded-words which decode into the start of the next
	// one, and for many parameters: 2 MiB took minutes, during which no other message could be stored. Each part
	// has up to two of these headers, and 499 parts with headers just below this limit take about 5 seconds.
	maxTolerantLength = 4096

	// maxMediaTypeLength is the longest media type of which the parameters are parsed at all. Those between the
	// two limits are parsed with the standard library, which takes linear time but is strict.
	maxMediaTypeLength = 64 << 10
)

// Parser parses messages with Mailpit's options. Unlike an enmime parser it can be shared, as each message
// is parsed with a parser of its own: what is limited by MaxBoundaries is counted for each message.
type Parser struct {
	opts []enmime.Option
}

// New returns a parser with Mailpit's options and RFC 2231 charset support.
// Additional options are applied after Mailpit's defaults.
func New(opts ...enmime.Option) *Parser {
	return &Parser{opts: opts}
}

// ReadEnvelope parses the message read from r.
func (p *Parser) ReadEnvelope(r io.Reader) (*enmime.Envelope, error) {
	return enmime.NewParser(append([]enmime.Option{
		enmime.DisableCharacterDetection(true),
		enmime.MaxMIMEParts(500),
		enmime.SetCustomParseMediaType(limitBoundaries(ParseMediaType, MaxBoundaries)),
	}, p.opts...)...).ReadEnvelope(r)
}

// limitBoundaries returns parse, which gives the boundary of only the first max different boundaries of
// multipart types. Any other is given as application/octet-stream, without its boundary, which is named as an
// invalid parameter: enmime keeps that part as an attachment (with a warning) rather than parsing the parts in
// it, so what is in it can still be downloaded. enmime parses the same header more than once, and a header
// with a boundary which was given before gets it again, so a part is never parsed as multipart one time and
// as data another.
func limitBoundaries(parse enmime.CustomParseMediaType, max int) enmime.CustomParseMediaType {
	given := map[string]struct{}{}

	return func(cType string) (string, map[string]string, []string, error) {
		mType, params, invalid, err := parse(cType)

		boundary, ok := params["boundary"]
		if !ok || err != nil || !strings.HasPrefix(strings.ToLower(mType), "multipart/") {
			return mType, params, invalid, err
		}

		if _, seen := given[boundary]; seen || len(given) < max {
			given[boundary] = struct{}{}
			return mType, params, invalid, err
		}

		delete(params, "boundary")

		return "application/octet-stream", params, append(invalid, "boundary"), err
	}
}

// ParseMediaType wraps enmime's tolerant media type parser, adding back any RFC 2231
// parameters in a charset other than utf-8 or us-ascii that the standard library dropped.
// Long values are parsed strictly, and very long ones without their parameters.
func ParseMediaType(cType string) (string, map[string]string, []string, error) {
	if len(cType) > maxMediaTypeLength {
		return parseWithoutParams(cType)
	}

	parse := mediatype.Parse
	if len(cType) > maxTolerantLength {
		parse = parseStrict
	}

	mType, params, invalid, err := parse(cType)
	if err != nil || !strings.Contains(cType, "*") {
		return mType, params, invalid, err
	}

	// mediatype.Parse returns a nil map (and nil error) when the media type is unparseable,
	// eg: a non-token character before the first ';'
	if params == nil {
		params = make(map[string]string)
	}

	// overrides any partial value the standard library kept from later continuation sections
	maps.Copy(params, decodeExtendedParams(cType))

	return mType, params, invalid, nil
}

// parseStrict parses a media type with the standard library. If that is not possible then its parameters are
// ignored, rather than returning an error for which the whole message would be rejected.
func parseStrict(cType string) (string, map[string]string, []string, error) {
	mType, params, err := mime.ParseMediaType(cType)
	if err != nil {
		return parseWithoutParams(cType)
	}

	return mType, params, nil, nil
}

// parseWithoutParams parses only what is before the first semicolon of a media type. A multipart type is given
// as application/octet-stream, as enmime rejects a message with a multipart type which has no boundary.
func parseWithoutParams(cType string) (string, map[string]string, []string, error) {
	base, _, _ := strings.Cut(cType, ";")
	if len(base) > maxTolerantLength {
		return "application/octet-stream", map[string]string{}, nil, nil
	}

	mType, params, invalid, err := mediatype.Parse(base)
	if strings.HasPrefix(strings.ToLower(mType), "multipart/") {
		mType = "application/octet-stream"
	}

	return mType, params, invalid, err
}

// segment is a single RFC 2231 parameter section, eg: name*0*=iso-8859-1”abc
type segment struct {
	index   int
	encoded bool
	value   string
}

// decodeExtendedParams returns the decoded values of all RFC 2231 extended parameters in a
// header value. Parameters that cannot be decoded are omitted.
func decodeExtendedParams(cType string) map[string]string {
	groups := make(map[string][]segment)

	for _, part := range splitParams(cType) {
		key, val, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)

		base, index, encoded, ok := parseKey(key)
		if !ok {
			continue
		}
		if strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`) && len(val) >= 2 {
			val = val[1 : len(val)-1]
		}
		groups[base] = append(groups[base], segment{index, encoded, val})
	}

	results := make(map[string]string)

	for base, segs := range groups {
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].index < segs[j].index })

		// only the first section carries the charset and language
		first := segs[0]
		if !first.encoded {
			continue
		}
		charset, rest, ok := splitCharset(first.value)
		if !ok {
			continue
		}
		if charset == "" || strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "us-ascii") {
			continue // handled by the standard library
		}

		var raw bytes.Buffer
		valid := true
		for i, s := range segs {
			v := s.value
			if i == 0 {
				v = rest
			}
			if s.encoded {
				dec, err := url.PathUnescape(v)
				if err != nil {
					valid = false
					break
				}
				v = dec
			}
			raw.WriteString(v)
		}
		if valid {
			results[base] = decodeCharset(charset, raw.Bytes())
		}
	}

	return results
}

// parseKey parses a parameter key into its base name, section index and whether it is encoded.
func parseKey(key string) (base string, index int, encoded, ok bool) {
	if !strings.Contains(key, "*") {
		return "", 0, false, false
	}
	base, suffix, _ := strings.Cut(key, "*")
	if base == "" {
		return "", 0, false, false
	}
	// suffix is one of: "" (name*), "N" (name*N), "N*" (name*N*)
	if suffix == "" {
		return base, 0, true, true
	}
	if strings.HasSuffix(suffix, "*") {
		encoded = true
		suffix = strings.TrimSuffix(suffix, "*")
	}
	index, err := strconv.Atoi(suffix)
	if err != nil || index < 0 {
		return "", 0, false, false
	}
	return base, index, encoded, true
}

// splitCharset splits "charset'language'value" into the charset and the value.
func splitCharset(s string) (charset, value string, ok bool) {
	charset, rest, ok := strings.Cut(s, "'")
	if !ok {
		return "", "", false
	}
	_, value, ok = strings.Cut(rest, "'")
	return charset, value, ok
}

// decodeCharset converts raw bytes to UTF-8, falling back to stripping invalid bytes when
// the charset is unknown.
func decodeCharset(charset string, raw []byte) string {
	enc, err := ianaindex.MIME.Encoding(charset)
	if err == nil && enc != nil {
		if out, err := enc.NewDecoder().Bytes(raw); err == nil {
			return string(out)
		}
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	return strings.ToValidUTF8(string(raw), "")
}

// splitParams splits a header value on semicolons that are not inside quotes.
func splitParams(s string) []string {
	var (
		parts []string
		start int
		quote bool
	)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if quote {
				i++
			}
		case '"':
			quote = !quote
		case ';':
			if !quote {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}
