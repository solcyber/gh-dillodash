package hygiene

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
)

// Test-only helpers: production code never calls these.

// PNGText is the text a PNG carries in its tEXt, zTXt and iTXt chunks
// (keywords and values), one entry per line. A file that is not a PNG
// gives nothing.
func PNGText(data []byte) []byte {
	const sig = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(data, []byte(sig)) {
		return nil
	}
	var out bytes.Buffer
	p := data[len(sig):]
	for len(p) >= 12 {
		n := int(binary.BigEndian.Uint32(p[:4]))
		typ := string(p[4:8])
		if n < 0 || 8+n+4 > len(p) {
			break
		}
		body := p[8 : 8+n]
		switch typ {
		case "tEXt":
			out.Write(bytes.ReplaceAll(body, []byte{0}, []byte{' '}))
			out.WriteByte('\n')
		case "zTXt":
			if k, rest, ok := bytes.Cut(body, []byte{0}); ok && len(rest) > 1 {
				out.Write(k)
				out.WriteByte(' ')
				out.Write(inflate(rest[1:]))
				out.WriteByte('\n')
			}
		case "iTXt":
			// keyword 0 flag method lang 0 translated 0 text
			parts := bytes.SplitN(body, []byte{0}, 2)
			if len(parts) == 2 && len(parts[1]) >= 2 {
				compressed := parts[1][0] == 1
				rest := bytes.SplitN(parts[1][2:], []byte{0}, 3)
				out.Write(parts[0])
				out.WriteByte(' ')
				for i, r := range rest {
					if i == 2 && compressed {
						r = inflate(r)
					}
					out.Write(r)
					out.WriteByte(' ')
				}
				out.WriteByte('\n')
			}
		}
		p = p[8+n+4:]
	}
	return out.Bytes()
}

// PDFText is the readable text of a PDF: its printable runs (the
// metadata, uncompressed content) and those of every stream that
// inflates. Glyph-encoded text may still hide; this is a net, not a
// parser.
func PDFText(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return nil
	}
	var out bytes.Buffer
	runs := func(b []byte) {
		for _, r := range printableRE.FindAll(b, -1) {
			out.Write(r)
			out.WriteByte('\n')
		}
	}
	runs(data)
	for _, m := range streamRE.FindAllSubmatch(data, -1) {
		runs(inflate(m[1]))
	}
	return out.Bytes()
}

func inflate(b []byte) []byte {
	r, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	defer r.Close()
	out, _ := io.ReadAll(io.LimitReader(r, 8<<20))
	return out
}
