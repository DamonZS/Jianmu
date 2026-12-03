package settings

import "testing"

func TestRouterCodeStaysLocal(t *testing.T) {
	settings := Settings{}
	settings.KeepOwn(Settings{RouterNoCode: true})
	if !settings.RouterNoCode {
		t.Fatal("sync enabled code mode against this computer's setting")
	}
	settings.KeepOwn(Settings{})
	if settings.RouterNoCode {
		t.Fatal("sync disabled code mode against this computer's setting")
	}
}
