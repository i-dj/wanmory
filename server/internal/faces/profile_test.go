package faces

import "testing"

func TestRoundLandmarks(t *testing.T) {
	got := string(roundLandmarks([]byte(`[[0.40070139567,0.290864594],[0.5,0.25]]`)))
	if got != `[[0.4007,0.2909],[0.5,0.25]]` {
		t.Fatalf("got %s", got)
	}
	// 认不出的格式原样给
	for _, raw := range []string{``, `null`, `{"x":1}`} {
		if got := string(roundLandmarks([]byte(raw))); raw != "" && got != raw && !(raw == "null" && got == "null") {
			t.Fatalf("%q → %q", raw, got)
		}
	}
	if round(-81.5612349, 5) != -81.56123 {
		t.Fatal(round(-81.5612349, 5))
	}
}
