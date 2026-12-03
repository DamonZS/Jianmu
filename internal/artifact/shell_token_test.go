package artifact

import "testing"

func TestShellTokenIsSeparate(t *testing.T) {
	sandbox(t)
	token, err := ShellToken("speech")
	if err != nil {
		t.Fatal(err)
	}
	page, err := PageToken("speech")
	if err != nil {
		t.Fatal(err)
	}
	if !ShellTokenOK("speech", token) || ShellTokenOK("other", token) || ShellTokenOK("speech", page) || ShellTokenOK("speech", "") || PageTokenOK("speech", token) {
		t.Fatal("shell tokens must authorize only their artifact's shell")
	}
}
