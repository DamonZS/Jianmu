package gui

import (
	"sort"

	"github.com/DamonZS/Jianmu/internal/usage"
)

type memoryUsage struct {
	usage.Totals
	Rows []memoryUsageRow `json:"rows"`
}

type memoryUsageRow struct {
	usage.Totals
	Agent string `json:"agent"`
	Model string `json:"model"`
	Kind  string `json:"kind"`
}

func memoryUsageToday() memoryUsage {
	since := usage.Today.Since(usage.Clock())
	type modelKind struct{ agent, model, kind string }
	groups := map[modelKind][]usage.Record{}
	usage.Visit(since, func(record usage.Record) {
		if record.IsRejected() || record.Agent != "hindsight" && record.Agent != "memory" {
			return
		}
		key := modelKind{record.Agent, record.Model, record.Kind}
		groups[key] = append(groups[key], record)
	})
	totalOf := usage.NewPricer()
	out := memoryUsage{Rows: []memoryUsageRow{}}
	for key, records := range groups {
		totals := totalOf(records)
		out.Rows = append(out.Rows, memoryUsageRow{
			Agent: key.agent, Model: key.model, Kind: key.kind, Totals: totals,
		})
		out.Calls += totals.Calls
		out.Input += totals.Input
		out.Output += totals.Output
		out.CacheRead += totals.CacheRead
		out.CacheWrite += totals.CacheWrite
		out.CacheUnknown += totals.CacheUnknown
		out.CacheUnknownCalls += totals.CacheUnknownCalls
		out.Cost += totals.Cost
		out.Unpriced += totals.Unpriced
	}
	sort.Slice(out.Rows, func(first, second int) bool {
		left, right := out.Rows[first], out.Rows[second]
		if left.Agent != right.Agent {
			return left.Agent < right.Agent
		}
		if left.Model != right.Model {
			return left.Model < right.Model
		}
		return left.Kind < right.Kind
	})
	return out
}
