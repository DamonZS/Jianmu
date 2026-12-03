package routes

import (
	"slices"
	"testing"
	"time"
)

func TestFreeCheapestSpendsFreeThenCheapest(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	at := func(hours int) time.Time { return now.Add(time.Duration(hours) * time.Hour) }
	seats := []Seat{
		{Key: "dear", Known: true, Used: 10, Soon: []time.Time{at(1)}, Priced: true, Cost: 15},
		{Key: "same-late", Known: true, Used: 10, Soon: []time.Time{at(90)}, Priced: true, Cost: 3},
		{Key: "free-late", Known: true, FreePlan: true, Used: 40, Soon: []time.Time{at(72)}, Priced: true, Cost: 3},
		{Key: "unpriced", Known: true, Used: 10, Soon: []time.Time{at(2)}},
		{Key: "same-soon", Known: true, Used: 50, Lapse: at(20), Priced: true, Cost: 3 + 1e-9},
		{Key: "free-soon", Known: true, Free: true, Used: 70, Lapse: at(20), Priced: true},
		{Key: "same-untold", Priced: true, Cost: 3},
		{Key: "cheapest", Priced: true, Cost: 0.6},
		{Key: "free-spent", FreePlan: true, Spent: true, Soon: []time.Time{at(3)}},
		{Key: "paid-spent", Known: true, Used: 100, Soon: []time.Time{at(4)}, Priced: true, Cost: 0.1},
	}
	strategy, ok := Builtin["free-cheap"]
	if !ok {
		t.Fatal("free-cheap is not registered")
	}
	var got []string
	for _, index := range Apply(strategy, "group/x", seats) {
		got = append(got, seats[index].Key)
	}
	want := []string{"free-soon", "free-late", "cheapest", "same-soon", "same-late", "same-untold", "dear", "unpriced", "free-spent", "paid-spent"}
	if !slices.Equal(got, want) {
		t.Fatalf("Free, then cheapest ordered %v, want %v", got, want)
	}
	if !strategy.ByFree || !strategy.ByPlan || !strategy.ByPrice {
		t.Fatalf("free-cheap must request free, plan and price data: %+v", strategy)
	}
	if got := Apply(FreeExpiring, "group/x", seats); got[2] != 0 {
		t.Fatalf("FreeExpiring must still put Smart's paid choice first: %v", got)
	}
}

func TestFreeCheapestStableTies(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	seats := []Seat{
		{Priced: true, Cost: 3, CacheCost: 1, Lapse: now},
		{Priced: true, Cost: 3, CacheCost: 0.5, Lapse: now.Add(time.Hour)},
		{Priced: true, Cost: 3, CacheCost: 0.5, Lapse: now.Add(90 * time.Minute)},
		{FreePlan: true},
		{Free: true, Lapse: now},
		{Free: true, Lapse: now.Add(20 * time.Minute)},
		{},
		{},
	}
	strategy, ok := Builtin["free-cheap"]
	if !ok {
		t.Fatal("free-cheap is not registered")
	}
	if got := Apply(strategy, "group/ties", seats); !slices.Equal(got, []int{4, 5, 3, 1, 2, 0, 6, 7}) {
		t.Fatalf("cache price, hourly expiry and stable ties: %v", got)
	}
}
