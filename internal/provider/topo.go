package provider

// TopoReduce's device-bound relay. A grant is signed by internal/topo just
// before a request goes out; the DPoP credential is never written to
// providers.json or shown to the window. ImportTopo keeps one provider per
// user and token so importing the same grant twice updates that provider.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/DamonZS/Jianmu/internal/filelock"
	"github.com/DamonZS/Jianmu/internal/filememo"
	"github.com/DamonZS/Jianmu/internal/topo"
)

const (
	topoPreset  = "toporeduce"
	topoAPIHost = "api.toporeduce.cn"
)

// topoModelsURL is the official list of the models a grant is allowed. Tests
// point it at a local fixture; production always asks the official host.
var topoModelsURL = "https://api.toporeduce.cn/v1/models"

// topoSignRelay is internal/topo's signer, replaced in tests that have no
// device credential.
var topoSignRelay = topo.SignRelay

// topoClient asks the model list. It follows only same-origin redirects so
// the DPoP proof can't be carried to another host.
var topoClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: KeepsCredentials}

// topoImportMu keeps two imports from reading providers.json before either
// writes it, in this jianmu and across jianmus.
var topoImportMu = filelock.Mutex{
	Path:   func() string { return Path() + ".lock" },
	Locked: func() { filememo.Look(Path()) },
}

// IsTopo reports whether the provider was imported from a device-bound
// TopoReduce grant. A plain provider from the toporeduce preset keeps its
// API key and is not one.
func (p Provider) IsTopo() bool { return p.Preset == topoPreset && p.TopoGrant != "" }

func (p Provider) topoReady() bool {
	account := topo.Current()
	return account.ID != 0 && account.ID == p.TopoUser && account.DeviceID == p.TopoDevice
}

// TopoOfficialURL says whether u is an official TopoReduce API address, the
// only place a DPoP credential may be sent.
func TopoOfficialURL(u *url.URL) bool {
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return strings.EqualFold(u.Host, topoAPIHost)
}

// SignTopo puts the grant's DPoP authorization and proof on req, and only on
// an official TopoReduce address. A topo provider never sends a raw API key
// or any other authorization header, there or elsewhere.
func (p Provider) SignTopo(ctx context.Context, req *http.Request) error {
	if !p.IsTopo() || req == nil {
		return nil
	}
	stripTopoAuth(req.Header)
	if !TopoOfficialURL(req.URL) {
		return fmt.Errorf("topo: refusing to sign a request to %s", req.URL.Host)
	}
	return topoSignRelay(ctx, req, p.TopoGrant)
}

// stripTopoAuth removes credentials a provider's key, a user's headers or a
// client may have put on the request before the grant signs it.
func stripTopoAuth(h http.Header) {
	for k := range h {
		if topoAuthHeader(k) {
			h.Del(k)
		}
	}
}

func topoAuthHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "x-api-key", "api-key", "x-goog-api-key", "x-topo-key", "dpop":
		return true
	}
	return false
}

// ImportTopo adds or updates the provider for a device-bound grant, asking
// the official model list with that grant's signature first. A provider
// already imported for the same user and token is updated in place: its
// model picks that the user changed are kept, as are its custom settings.
// A new provider is kept out of the groups jianmu finds by itself.
func ImportTopo(ctx context.Context, g topo.Grant) (providerID string, err error) {
	if strings.TrimSpace(g.ID) == "" {
		return "", errors.New("the topo grant has no id")
	}
	models, err := fetchTopoModels(ctx, g.ID)
	if err != nil {
		return "", err
	}
	if len(models) == 0 {
		return "", errors.New("the topo grant is allowed no models")
	}
	topoImportMu.Lock()
	defer topoImportMu.Unlock()
	f, err := read()
	if err != nil {
		return "", err
	}
	old := findTopoProvider(f.Providers, g)
	var p Provider
	if old != nil {
		p = updateTopoProvider(*old, g, models)
	} else {
		p = newTopoProvider(g, models)
		p.ID = freeID(p.ID)
	}
	if err := Save(p); err != nil {
		return p.ID, err
	}
	if old == nil {
		if err := SetAutoGroupSkip(append(AutoGroupSkip(), p.ID)); err != nil {
			return p.ID, err
		}
	}
	return p.ID, nil
}

// findTopoProvider is the provider ImportTopo already made for g's user and
// token.
func findTopoProvider(ps []Provider, g topo.Grant) *Provider {
	for i := range ps {
		p := &ps[i]
		if p.Preset != topoPreset {
			continue
		}
		if p.TopoGrant != "" && p.TopoUser == g.UserID && p.TopoToken == g.TokenID {
			return p
		}
	}
	return nil
}

// topoProviderID is one provider per user and token, stable across grants
// reissued for that token.
func topoProviderID(user, token int) string {
	return fmt.Sprintf("toporeduce-u%d-t%d", user, token)
}

func topoName(g topo.Grant) string {
	name := "拓扑API"
	if n := strings.TrimSpace(g.Name); n != "" && !strings.EqualFold(n, name) {
		name += " · " + n
	}
	return name
}

func newTopoProvider(g topo.Grant, models []string) Provider {
	pr := Preset(topoPreset)
	p := Provider{
		ID:         topoProviderID(g.UserID, g.TokenID),
		Name:       topoName(g),
		Icon:       pr.Icon,
		Preset:     pr.ID,
		Chat:       pr.Chat,
		Responses:  pr.Chat,
		Anthropic:  pr.Anthropic,
		Gemini:     pr.Anthropic + "/v1beta",
		Website:    pr.Website,
		KeysURL:    pr.KeysURL,
		Models:     slices.Clone(models),
		ListOff:    true,
		TopoGrant:  g.ID,
		TopoDevice: g.DeviceID,
		TopoUser:   g.UserID,
		TopoToken:  g.TokenID,
		TopoModels: slices.Clone(models),
	}
	if pr.Catalog != "" {
		p.Catalog = pr.Catalog
	}
	return p
}

// updateTopoProvider keeps what the user changed and refreshes the grant and
// the models while the picks are still the ones the last import made.
func updateTopoProvider(p Provider, g topo.Grant, models []string) Provider {
	pr := Preset(topoPreset)
	p.TopoGrant, p.TopoUser, p.TopoToken = g.ID, g.UserID, g.TokenID
	p.TopoDevice = g.DeviceID
	p.Preset = topoPreset
	for _, f := range []struct {
		dst *string
		src string
	}{
		{&p.Chat, pr.Chat}, {&p.Responses, pr.Chat},
		{&p.Anthropic, pr.Anthropic}, {&p.Gemini, pr.Anthropic + "/v1beta"},
		{&p.Website, pr.Website}, {&p.KeysURL, pr.KeysURL},
	} {
		if *f.dst == "" {
			*f.dst = f.src
		}
	}
	if p.Icon == "" {
		p.Icon = pr.Icon
	}
	if p.Catalog == "" {
		p.Catalog = pr.Catalog
	}
	if !p.NoModels && (len(p.Models) == 0 || slices.Equal(normalModels(p.Models), normalModels(p.TopoModels))) {
		p.Models = slices.Clone(models)
		p.TopoModels = slices.Clone(models)
	}
	p.ListOff = true
	// The grant signs; a key or balance token left in providers.json by
	// hand is never sent and must not stay there.
	p.Key, p.KeyName, p.KeyProtocol, p.KeyWeight, p.KeyPlan = "", "", "", 0, ""
	p.Keys = nil
	p.BalanceToken = ""
	p.AccessKeyID, p.SecretAccessKey = "", ""
	p.Vertex = nil
	for k := range p.Headers {
		if topoAuthHeader(k) {
			delete(p.Headers, k)
		}
	}
	return p
}

// fetchTopoModels asks the official list with the grant's signature, never
// a raw API key.
func fetchTopoModels(ctx context.Context, grantID string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, topoModelsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if err := topoSignRelay(ctx, req, grantID); err != nil {
		return nil, err
	}
	res, err := topoClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("topo's model list answered %s", res.Status)
	}
	models, err := topoModelsFrom(b)
	if err != nil {
		return nil, err
	}
	return models, nil
}

// topoModelsFrom reads the ids out of OpenAI's {"data":[{"id":…}]}, a
// provider's {"models":[{"id":…}]}, or either as plain strings.
func topoModelsFrom(b []byte) ([]string, error) {
	var listed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &listed); err == nil {
		var ids []string
		for _, m := range listed.Data {
			ids = append(ids, m.ID)
		}
		for _, m := range listed.Models {
			ids = append(ids, m.ID)
		}
		if len(ids) > 0 {
			return topoModelIDs(ids), nil
		}
	}
	var names struct {
		Data   []string `json:"data"`
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(b, &names); err == nil {
		if ids := topoModelIDs(append(names.Data, names.Models...)); len(ids) > 0 {
			return ids, nil
		}
	}
	var plain []string
	if err := json.Unmarshal(b, &plain); err == nil {
		if ids := topoModelIDs(plain); len(ids) > 0 {
			return ids, nil
		}
	}
	return nil, errors.New("topo's model list names no models")
}

func topoModelIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
