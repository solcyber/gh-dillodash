package ghapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// blobOidsChunk is how many expressions one request reads.
const blobOidsChunk = 100

// blobOidsQuery reads expressions $e0..$e<k-1> of one repo, one alias
// each (o0..) under p0.
func blobOidsQuery(k int) string {
	var vars, fields strings.Builder
	for i := range k {
		fmt.Fprintf(&vars, ", $e%d: String!", i)
		fmt.Fprintf(&fields, "    o%d: object(expression: $e%d) { oid }\n", i, i)
	}
	return "query($owner: String!, $name: String!" + vars.String() + ") {\n  " + rateLimitField +
		"\n  p0: repository(owner: $owner, name: $name) {\n" + fields.String() + "  }\n}\n"
}

// BlobOids reads the object id each Git revision expression names
// ("<commit>:<path>", "<commit>^1:<path>"), blobOidsChunk to a request.
// An expression that names nothing (no such path at that commit) maps
// to "". An expression GitHub did not answer for is absent from the
// map; the first error is returned beside what was read.
func (c *GitHub) BlobOids(ctx context.Context, repo model.Repo, exprs []string) (map[string]string, error) {
	out := map[string]string{}
	var first error
	for start := 0; start < len(exprs); start += blobOidsChunk {
		chunk := exprs[start:min(start+blobOidsChunk, len(exprs))]
		vars := repoVars(repo)
		for i, e := range chunk {
			vars[fmt.Sprintf("e%d", i)] = e
		}
		data, errs, err := c.graphql(ctx, blobOidsQuery(len(chunk)), vars)
		if err != nil {
			if first == nil {
				first = err
			}
			if IsRateLimit(err) || ctx.Err() != nil {
				return out, first
			}
			continue
		}
		// an error on the repository itself leaves every alias unknown:
		// a null there is not an answer
		whole := false
		for _, ge := range errs {
			if len(ge.Path) == 1 && ge.pathIs("p0") {
				whole = true
			}
		}
		if whole {
			if first == nil {
				first = &Error{Message: "repository read failed"}
			}
			continue
		}
		var byAlias map[string]json.RawMessage
		if ok, err := data.get("p0", &byAlias); err != nil || !ok {
			if first == nil {
				first = &Error{Message: "repository not visible to this token"}
			}
			continue
		}
	expr:
		for i, e := range chunk {
			alias := fmt.Sprintf("o%d", i)
			raw, ok := byAlias[alias]
			if !ok {
				continue // not answered: unknown
			}
			// an error on this alias is a read that failed, not a path
			// that isn't there
			for _, ge := range errs {
				if ge.pathIs("p0", alias) {
					continue expr
				}
			}
			if isNull(raw) {
				out[e] = ""
				continue
			}
			var obj struct {
				Oid string `json:"oid"`
			}
			if err := json.Unmarshal(raw, &obj); err != nil || obj.Oid == "" {
				continue
			}
			out[e] = obj.Oid
		}
	}
	return out, first
}
