package model

import (
	"reflect"
	"testing"
)

func TestCommentPrefixes(t *testing.T) {
	cases := []struct {
		lang Lang
		want []string
	}{
		{Python, []string{"#"}},
		{Ruby, []string{"#"}},
		{Php, []string{"//", "#", "/*", "* ", "*/"}},
		{Powershell, []string{"#", "<#"}},
		{Ts, []string{"//", "/*", "* ", "*/"}},
		{Java, []string{"//", "/*", "* ", "*/"}},
	}
	for _, c := range cases {
		if got := c.lang.CommentPrefixes(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.lang, got, c.want)
		}
	}
}
