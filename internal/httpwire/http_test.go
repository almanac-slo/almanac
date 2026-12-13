package httpwire

import (
	"net/http"
	"testing"
)

func TestJSONContent(t *testing.T) {
	for _, test := range []struct {
		values []string
		want   bool
	}{
		{[]string{"application/json"}, true},
		{[]string{"Application/JSON; Charset=\"UTF-8\""}, true},
		{nil, false},
		{[]string{""}, false},
		{[]string{"application/json", "application/json"}, false},
		{[]string{"text/plain"}, false},
		{[]string{"application/json; charset"}, false},
		{[]string{"application/json; charset=latin1"}, false},
		{[]string{"application/json; profile=test"}, false},
		{[]string{"application/json; charset=utf-8; profile=test"}, false},
	} {
		r := &http.Request{Header: http.Header{"Content-Type": test.values}}
		if got := JSONContent(r); got != test.want {
			t.Errorf("Content-Type %q: got %t, want %t", test.values, got, test.want)
		}
	}
}
