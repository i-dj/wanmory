package assets

import (
	"net/url"
	"slices"
	"testing"
)

// 星级可以筛几个：重复的只算一次，写错的要报错
func TestParseRatings(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []int
		ok   bool
	}{
		{"", nil, true},
		{"3", []int{3}, true},
		{"1,4,4", []int{1, 4}, true},
		{"0", nil, false},
		{"6", nil, false},
		{"2,", nil, false},
		{"a", nil, false},
	} {
		f, err := ParseFilter(url.Values{"rating": {c.in}})
		if (err == nil) != c.ok || c.ok && !slices.Equal(f.Ratings, c.want) {
			t.Errorf("rating=%q: %v, %v", c.in, f.Ratings, err)
		}
	}
}
