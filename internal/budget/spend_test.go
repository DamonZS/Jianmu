package budget

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/access"
	"github.com/DamonZS/Jianmu/internal/settings"
	"github.com/DamonZS/Jianmu/internal/testenv"
	"github.com/DamonZS/Jianmu/internal/usage"
)

func TestAllWithSpendSumsEveryKeysWindows(t *testing.T) {
	for _, zone := range []string{"UTC", "America/Los_Angeles", "Asia/Shanghai", "Pacific/Kiritimati"} {
		t.Run(zone, func(t *testing.T) {
			home := t.TempDir()
			testenv.SetHome(t, home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
			Forget()
			t.Cleanup(Forget)
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			in, out, zero := 2.0, 10.0, 0.0
			if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
				"p/m": {Input: &in, Output: &out, CacheRead: &zero, CacheWrite: &zero},
			}}); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 11, 15, 12, 0, 0, 0, loc)
			day, _ := access.Window("day", now)
			month, _ := access.Window("month", now)
			keys := []access.Key{{ID: "open"}, {ID: "held", Limit: &access.Limit{Period: "day", Tokens: 10_000}}, {ID: "unused"}}
			for _, record := range []usage.Record{
				{Time: day, Provider: "p", Model: "m", Input: 1000, Output: 100, CacheWrite: 50, CacheRead: 9000, CallerKeyID: "open"},
				{Time: now, Provider: "p", Model: "m", Input: 500, CallerKeyID: "child", CallerIssuerID: "open"},
				{Time: now, Provider: "q", Model: "unknown", Input: 100, CallerKeyID: "open"},
				{Time: month, Provider: "p", Model: "m", Input: 2000, CallerKeyID: "open"},
				{Time: month.Add(-time.Second), Provider: "p", Model: "m", Input: 3000, CallerKeyID: "open"},
				{Time: now, Provider: "p", Model: "m", Input: 700, CallerKeyID: "held"},
				{Time: now, Model: "m", Input: 4000, Status: 401, CallerKeyID: "open"},
				{Time: now, Provider: "p", Model: "m", Input: 8000, Source: usage.SourceReported, CallerKeyID: "open"},
				{Time: now, Provider: "p", Model: "m", Input: 8000, Source: usage.SourceProbe, CallerKeyID: "open"},
			} {
				if record.Status == 0 {
					record.Status = 200
				}
				Append(record)
			}
			check := func(name string, got, want Spend) {
				t.Helper()
				if got.Calls != want.Calls || got.Tokens != want.Tokens || got.Unpriced != want.Unpriced || math.Abs(got.Cost-want.Cost) > 1e-9 {
					t.Fatalf("%s = %+v, want %+v", name, got, want)
				}
			}
			all, spend := AllWithSpend(keys, now)
			check("Open today", spend[0].Today, Spend{Calls: 3, Tokens: 1750, Cost: .004, Unpriced: 1})
			check("Open month", spend[0].Month, Spend{Calls: 4, Tokens: 3750, Cost: .008, Unpriced: 1})
			check("Open total", spend[0].Total, Spend{Calls: 5, Tokens: 6750, Cost: .014, Unpriced: 1})
			check("Held total", spend[1].Total, Spend{Calls: 1, Tokens: 700, Cost: .0014})
			if spend[2] != (Spending{}) || !reflect.DeepEqual(all, AllOf(keys, now)) {
				t.Fatalf("unused spend or limits changed: %+v, %+v", spend[2], all)
			}
			Append(usage.Record{Time: now, Provider: "p", Model: "m", Output: 1000, Status: 200, CallerKeyID: "open"})
			_, spend = AllWithSpend(keys, now)
			check("Open today after append", spend[0].Today, Spend{Calls: 4, Tokens: 2750, Cost: .014, Unpriced: 1})
			check("Open total after append", spend[0].Total, Spend{Calls: 6, Tokens: 7750, Cost: .024, Unpriced: 1})
		})
	}
}
