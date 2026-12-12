package httpwire

import (
	"strconv"
	"strings"
)

func ETag(kind, id string, version int64) string {
	return `"` + kind + ":" + id + ":" + strconv.FormatInt(version, 10) + `"`
}
func ParseETag(values []string, kind, id string) (int64, bool) {
	if len(values) != 1 {
		return 0, false
	}
	return Version(values[0], kind, id)
}

func Version(value, kind, id string) (int64, bool) {
	prefix := `"` + kind + ":" + id + ":"
	if !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, `"`) {
		return 0, false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(value, prefix), `"`)
	version, err := strconv.ParseInt(raw, 10, 64)
	return version, err == nil && version > 0 && strconv.FormatInt(version, 10) == raw
}
