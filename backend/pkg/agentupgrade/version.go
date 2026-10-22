// Package agentupgrade contains the narrow Agent upgrade contract. / R-NODE-07、U-046。
package agentupgrade

import (
	"errors"
	"regexp"
	"strings"
)

var ErrVersion = errors.New("AGENT_UPGRADE_VERSION_REJECTED")
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

func parseVersion(s string) ([]string, error) {
	m := versionPattern.FindStringSubmatch(s)
	if len(s) > 128 || m == nil {
		return nil, ErrVersion
	}
	if m[4] != "" {
		for _, p := range strings.Split(m[4], ".") {
			if numeric(p) && len(p) > 1 && p[0] == '0' {
				return nil, ErrVersion
			}
		}
	}
	return m, nil
}
func numeric(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}
func numberCompare(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// Compare implements strict SemVer precedence without integer overflow. / 构建元数据不参与排序。
func Compare(a, b string) (int, error) {
	x, e := parseVersion(a)
	if e != nil {
		return 0, e
	}
	y, e := parseVersion(b)
	if e != nil {
		return 0, e
	}
	for i := 1; i <= 3; i++ {
		if c := numberCompare(x[i], y[i]); c != 0 {
			return c, nil
		}
	}
	if x[4] == y[4] {
		return 0, nil
	}
	if x[4] == "" {
		return 1, nil
	}
	if y[4] == "" {
		return -1, nil
	}
	xs, ys := strings.Split(x[4], "."), strings.Split(y[4], ".")
	for i := 0; i < min(len(xs), len(ys)); i++ {
		a, b := xs[i], ys[i]
		var c int
		switch {
		case numeric(a) && numeric(b):
			c = numberCompare(a, b)
		case numeric(a):
			c = -1
		case numeric(b):
			c = 1
		default:
			c = strings.Compare(a, b)
		}
		if c != 0 {
			return c, nil
		}
	}
	if len(xs) < len(ys) {
		return -1, nil
	}
	return 1, nil
}

// Eligible never compares the master version or release dates. / U-046：minimum <= current < target。
func Eligible(current, target, minimum string) error {
	a, e := Compare(current, minimum)
	if e != nil || a < 0 {
		return ErrVersion
	}
	b, e := Compare(current, target)
	if e != nil || b >= 0 {
		return ErrVersion
	}
	return nil
}
