package usageapi

import (
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/usage"
)

type namer struct {
	agents map[string]*Named
	which  func(string) Named
	access map[string]string
	pub    func(string) string
}

func newNamer() namer {
	all := provider.All()
	n := namer{agents: clients(), which: providerFaces(all), access: map[string]string{}, pub: provider.PublicRefs()}
	for _, pr := range all {
		if pr.Account != nil {
			n.access[pr.ID] = "subscription"
		} else if pr.Key != "" {
			n.access[pr.ID] = "api"
		}
	}
	return n
}

func (n namer) who(id string) Named {
	if agent := n.agents[id]; agent != nil {
		return Named{ID: id, Name: agent.Name, Icon: agent.Icon}
	}
	return Named{ID: id, Name: id, Icon: "generic"}
}

func (n namer) row(r usage.Row, callerLabels, computerNames map[string]string) Row {
	agent := n.who(r.Agent)
	lr := Row{Row: r, AgentName: agent.Name, Icon: agent.Icon, ProviderName: n.which(r.Provider).Name, Canceled: r.Canceled()}
	if n.pub != nil {
		lr.Model, lr.Requested = n.pub(r.Model), n.pub(r.Requested)
	}
	if r.Source != "log" && r.Source != usage.SourceReported {
		lr.Access = n.access[r.Provider]
	}
	if r.Priced && r.OwnCost == nil {
		if model := provider.PricedNameFor(r.Provider, r.Model); model != r.Model {
			lr.PricingModel = model
		}
	}
	lr.CallerKeyLabel = callerLabels[r.CallerKeyID]
	if r.Computer != "" {
		lr.ComputerName = computerNames[r.Computer]
		if lr.ComputerName == "" {
			lr.ComputerName = r.Computer
		}
	}
	return lr
}
