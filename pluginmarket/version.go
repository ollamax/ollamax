package pluginmarket

import (
	"fmt"
	"strconv"
	"strings"
)

// Ollamax versions may carry four numeric components (e.g. 0.0.0.1) and an
// optional SemVer prerelease suffix (e.g. 0.0.0.1-beta1). Go's x/mod/semver
// only accepts three components, so we implement a small comparator that
// accepts both three- and four-part numeric versions.
type parsedVersion struct {
	nums []int
	pre  string
}

func parseVersion(s string) (parsedVersion, error) {
	if s == "" || strings.HasPrefix(s, "v") || strings.HasPrefix(s, "=") || strings.TrimSpace(s) != s {
		return parsedVersion{}, fmt.Errorf("invalid version %q", s)
	}
	core := s
	pre := ""
	if idx := strings.Index(s, "-"); idx >= 0 {
		core = s[:idx]
		pre = s[idx+1:]
		if pre == "" {
			return parsedVersion{}, fmt.Errorf("empty prerelease in %q", s)
		}
	}
	if strings.Contains(s, "+") {
		idx := strings.Index(s, "+")
		build := s[idx+1:]
		if build == "" {
			return parsedVersion{}, fmt.Errorf("empty build metadata in %q", s)
		}
		if pre != "" {
			pre = pre[:strings.Index(pre, "+")] // strip build from prerelease
		}
		core = s[:idx]
	}
	parts := strings.Split(core, ".")
	if len(parts) < 3 || len(parts) > 4 {
		return parsedVersion{}, fmt.Errorf("version %q must have 3 or 4 numeric components", s)
	}
	nums := make([]int, 4)
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return parsedVersion{}, fmt.Errorf("version %q has invalid numeric component %q", s, p)
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return parsedVersion{}, fmt.Errorf("version %q has non-numeric component %q", s, p)
		}
		nums[i] = n
	}
	if pre != "" {
		for _, part := range strings.Split(pre, ".") {
			if part == "" {
				return parsedVersion{}, fmt.Errorf("version %q has empty prerelease identifier", s)
			}
		}
	}
	return parsedVersion{nums: nums, pre: pre}, nil
}

func validVersion(s string) bool {
	_, err := parseVersion(s)
	return err == nil
}

// compareVersions returns -1, 0 or 1 per SemVer precedence.
func compareVersions(a, b string) (int, error) {
	av, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	bv, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 4; i++ {
		if av.nums[i] != bv.nums[i] {
			if av.nums[i] < bv.nums[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	if av.pre == bv.pre {
		return 0, nil
	}
	if av.pre == "" {
		return 1, nil
	}
	if bv.pre == "" {
		return -1, nil
	}
	ap := strings.Split(av.pre, ".")
	bp := strings.Split(bv.pre, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		if ap[i] == bp[i] {
			continue
		}
		an, aerr := strconv.Atoi(ap[i])
		bn, berr := strconv.Atoi(bp[i])
		switch {
		case aerr == nil && berr == nil:
			if an < bn {
				return -1, nil
			}
			return 1, nil
		case aerr == nil:
			return -1, nil // numeric identifiers rank lower than alphanumeric
		case berr == nil:
			return 1, nil
		default:
			if ap[i] < bp[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	if len(ap) < len(bp) {
		return -1, nil
	}
	return 1, nil
}
