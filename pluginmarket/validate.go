package pluginmarket

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var (
	pluginIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(/[a-z0-9][a-z0-9-]*)?$`)
	hexLower        = regexp.MustCompile(`^[0-9a-f]+$`)
)

// validHexDigest reports whether s is exactly n lowercase hex characters.
func validHexDigest(s string, n int) bool {
	if len(s) != n || !hexLower.MatchString(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// cleanRelPath validates a relative POSIX path: non-empty segments, no "..",
// no leading slash, no backslashes, and no Windows drive prefix.
func cleanRelPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || strings.Contains(p, ":") {
		return false
	}
	if len(p) > 0 && p[0] == '\\' {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return path.Clean(p) == p
}

// httpsURL parses u and requires scheme https, a host, and no credentials or fragment.
func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	if u.User != nil || strings.Contains(raw, "#") {
		return false
	}
	return true
}

// httpOrHTTPSURL allows http(s) for documentation links (homepage, repository web page).
func httpOrHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return false
	}
	return u.User == nil
}

// MatchVersionRange reports whether version satisfies a comma-separated range
// of space-separated clauses such as ">=0.1.0 <1.0.0, >=1.2.0".
// An empty expression or "*" matches any version.
func MatchVersionRange(version, expr string) (bool, error) {
	if !validVersion(version) {
		return false, fmt.Errorf("invalid version %q", version)
	}
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "*" {
		return true, nil
	}
	// Support OR groups separated by "||", AND clauses separated by spaces or commas.
	for _, group := range strings.Split(expr, "||") {
		group = strings.ReplaceAll(group, ",", " ")
		fields := strings.Fields(group)
		if len(fields) == 0 {
			return false, fmt.Errorf("empty range clause in %q", expr)
		}
		groupOK := true
		for _, clause := range fields {
			ok, err := matchClause(version, clause)
			if err != nil {
				return false, err
			}
			if !ok {
				groupOK = false
				break
			}
		}
		if groupOK {
			return true, nil
		}
	}
	return false, nil
}

func matchClause(version, clause string) (bool, error) {
	clause = strings.TrimSpace(clause)
	if clause == "*" || clause == "" {
		return true, nil
	}
	op := "="
	for _, prefix := range []string{">=", "<=", "!=", ">", "<", "="} {
		if strings.HasPrefix(clause, prefix) {
			op = prefix
			clause = strings.TrimSpace(strings.TrimPrefix(clause, prefix))
			break
		}
	}
	if !validVersion(clause) {
		return false, fmt.Errorf("invalid version range clause %q", clause)
	}
	cmp, err := compareVersions(version, clause)
	if err != nil {
		return false, err
	}
	switch op {
	case "=":
		return cmp == 0, nil
	case "!=":
		return cmp != 0, nil
	case ">=":
		return cmp >= 0, nil
	case "<=":
		return cmp <= 0, nil
	case ">":
		return cmp > 0, nil
	case "<":
		return cmp < 0, nil
	}
	return false, fmt.Errorf("unsupported operator %q", op)
}

// ValidateRangeExpr checks that a range expression is syntactically valid.
func ValidateRangeExpr(expr string) error {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}
	for _, group := range strings.Split(expr, "||") {
		group = strings.ReplaceAll(group, ",", " ")
		fields := strings.Fields(group)
		if len(fields) == 0 {
			return fmt.Errorf("empty range clause in %q", expr)
		}
		for _, clause := range fields {
			if _, err := matchClause("0.0.0", clause); err != nil {
				return err
			}
		}
	}
	return nil
}
