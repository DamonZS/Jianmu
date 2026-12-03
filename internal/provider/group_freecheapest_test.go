package provider

import (
	"testing"

	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestGroupFreeCheapestSaved(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	if err := Save(Provider{ID: "free-cheap-relay", Name: "Relay", Key: "test-key", Chat: "https://relay.example/v1", Models: []string{"m"}, Routing: "free-cheap"}); err != nil {
		t.Fatal(err)
	}
	if relay, err := Find("free-cheap-relay"); err != nil || relay.Routing != "" {
		t.Fatalf("a provider must retain Smart: %v %+v", err, relay)
	}
	if err := SaveGroup(Group{ID: "free-cheap-test", Name: "Free cheap test", Members: []string{"free-cheap-relay/m"}, Routing: "free-cheap"}); err != nil {
		t.Fatal(err)
	}
	group, _, ok := FindGroup("group/free-cheap-test")
	if !ok || group.Routing != "free-cheap" {
		t.Fatalf("group must retain free-cheap: found=%v group=%+v", ok, group)
	}
}
