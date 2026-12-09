package hygiene

import "regexp"

// text inside binary files: a PDF's content streams and the printable
// runs in a binary, which imagetext_test.go scans
var (
	streamRE    = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	printableRE = regexp.MustCompile(`[\x20-\x7e]{4,}`)
)
