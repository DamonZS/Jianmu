package artifact

import (
	"strings"
	"testing"
)

func TestShellPage(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		page, nonce := ShellPage(ShellConfig{Title: `</title><script>alert(1)</script>`, Src: "/a/test/", App: "/a/test/_api", Pinned: pinned})
		body := string(page)
		if nonce == "" || !strings.Contains(body, `nonce="`+nonce+`"`) || strings.Contains(body, `</title><script>alert(1)</script>`) {
			t.Fatal("the shell did not escape its title or nonce its script")
		}
		if strings.Contains(body, `rel="manifest"`) == pinned || !strings.Contains(body, `rel="icon"`) {
			t.Fatalf("pinned=%v: wrong app links", pinned)
		}
		csp := ShellCSP(nonce)
		if !strings.Contains(csp, "script-src 'nonce-"+nonce+"'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe-inline") {
			t.Fatalf("shell CSP: %s", csp)
		}
	}
}
