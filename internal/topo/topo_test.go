package topo

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func testSDK(base string) *sdk {
	s := newSDK()
	s.baseURL = base
	s.store = &memStore{}
	s.pollEvery = time.Millisecond
	s.http = newHTTPClient()
	return s
}

// seed creates a DPoP key and a valid sign-in without touching the network.
func seed(t *testing.T, s *sdk, access, refresh string, expires time.Time) {
	t.Helper()
	if err := s.load(); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	if err := s.ensureKeyLocked(); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.state.AccessToken = access
	s.state.RefreshToken = refresh
	s.state.ExpiresAt = expires.Unix()
	s.state.Account = Account{ID: 7, Name: "tester", DeviceID: "dev-7"}
	s.mu.Unlock()
	if err := s.persist(); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	defer r.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("decode %s body: %v", r.URL.Path, err)
		return map[string]any{}
	}
	return body
}

func TestDeviceFlowSavesAccount(t *testing.T) {
	var mu sync.Mutex
	tokenCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("DPoP") == "" {
			t.Errorf("%s has no DPoP proof", r.URL.Path)
		}
		switch r.URL.Path {
		case "/device/authorize":
			if r.Method != http.MethodPost {
				t.Errorf("authorize method %s", r.Method)
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("authorize must not carry an access token")
			}
			body := decodeBody(t, r)
			if body["name"] == "" {
				t.Error("authorize body has no name")
			}
			writeJSON(w, 200, `{"success":true,"data":{"device_code":"dc1","verification_uri_complete":"https://api.toporeduce.cn/jianmu/authorize?code=dc1"}}`)
		case "/oauth/token":
			body := decodeBody(t, r)
			if body["grant_type"] != "device_code" || body["device_code"] != "dc1" {
				t.Errorf("token body %v", body)
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("device token request must not carry an access token")
			}
			mu.Lock()
			tokenCalls++
			call := tokenCalls
			mu.Unlock()
			if call == 1 {
				writeJSON(w, 200, `{"success":true,"data":{"pending":true}}`)
				return
			}
			writeJSON(w, 200, `{"success":true,"data":{"access_token":"acc1","refresh_token":"ref1","expires_in":600,"account":{"id":7,"name":"tester","device_id":"dev-7"}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			writeJSON(w, 404, `{"success":false,"message":"not found"}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	url, err := s.start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://api.toporeduce.cn/jianmu/authorize?code=dc1" {
		t.Fatalf("authorization URL %q", url)
	}
	account, err := s.poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if account.ID != 7 || account.Name != "tester" || account.DeviceID != "dev-7" {
		t.Fatalf("account %+v", account)
	}
	if got := s.current(); got != account {
		t.Fatalf("cached account %+v", got)
	}
	if data, ok, err := s.store.Load(); err != nil || !ok || !strings.Contains(string(data), "ref1") {
		t.Fatalf("stored sign-in %q %v %v", data, ok, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if tokenCalls != 2 {
		t.Fatalf("token calls %d", tokenCalls)
	}
}

type proofHeaderJSON struct {
	Typ string `json:"typ"`
	Alg string `json:"alg"`
	JWK struct {
		Kty string `json:"kty"`
		Crv string `json:"crv"`
		X   string `json:"x"`
		Y   string `json:"y"`
	} `json:"jwk"`
}

type proofClaimsJSON struct {
	Htm string `json:"htm"`
	Htu string `json:"htu"`
	Iat int64  `json:"iat"`
	Jti string `json:"jti"`
	Ath string `json:"ath"`
}

func decodeProof(t *testing.T, proof string) (proofHeaderJSON, proofClaimsJSON) {
	t.Helper()
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		t.Fatalf("proof has %d parts", len(parts))
	}
	head, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	claimsRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	var headJSON proofHeaderJSON
	if err := json.Unmarshal(head, &headJSON); err != nil {
		t.Fatal(err)
	}
	var claims proofClaimsJSON
	if err := json.Unmarshal(claimsRaw, &claims); err != nil {
		t.Fatal(err)
	}
	if headJSON.Typ != "dpop+jwt" || headJSON.Alg != "ES256" || headJSON.JWK.Kty != "EC" || headJSON.JWK.Crv != "P-256" {
		t.Fatalf("proof header %+v", headJSON)
	}
	xb, err := base64.RawURLEncoding.DecodeString(headJSON.JWK.X)
	if err != nil {
		t.Fatal(err)
	}
	yb, err := base64.RawURLEncoding.DecodeString(headJSON.JWK.Y)
	if err != nil {
		t.Fatal(err)
	}
	if len(xb) != 32 || len(yb) != 32 {
		t.Fatalf("jwk coordinates are %d/%d bytes", len(xb), len(yb))
	}
	if len(sig) != 64 {
		t.Fatalf("signature is %d bytes", len(sig))
	}
	x := new(big.Int).SetBytes(xb)
	y := new(big.Int).SetBytes(yb)
	if !elliptic.P256().IsOnCurve(x, y) {
		t.Fatal("jwk point is not on P-256")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	sv := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:], r, sv) {
		t.Fatal("proof signature does not verify")
	}
	return headJSON, claims
}

func TestDPoPProofClaimsAndAuth(t *testing.T) {
	var mu sync.Mutex
	proofs := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proofs[r.URL.Path] = r.Header.Get("DPoP")
		mu.Unlock()
		switch r.URL.Path {
		case "/imports/imp 1/ack":
			if r.Header.Get("Authorization") != "" {
				t.Error("ack must not carry an access token")
			}
			writeJSON(w, 200, `{"success":true}`)
		case "/me":
			if r.Header.Get("Authorization") != "DPoP acc1" {
				t.Errorf("me authorization %q", r.Header.Get("Authorization"))
			}
			writeJSON(w, 200, `{"success":true,"data":{"id":7,"name":"tester","device_id":"dev-7","balance":{"wallet":"¥90.00","wallet_low":true,"plan":"¥200.00","plan_low":false}}}`)
		default:
			writeJSON(w, 404, `{"success":false}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if err := s.ack(context.Background(), "imp 1"); err != nil {
		t.Fatal(err)
	}
	profile, err := s.me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if profile.Balance == nil || *profile.Balance != (Balance{Wallet: "¥90.00", WalletLow: true, Plan: "¥200.00"}) {
		t.Fatalf("unexpected balance: %+v", profile.Balance)
	}

	mu.Lock()
	defer mu.Unlock()
	_, ack := decodeProof(t, proofs["/imports/imp 1/ack"])
	if ack.Htm != "POST" || ack.Ath != "" || ack.Jti == "" || ack.Iat == 0 {
		t.Fatalf("ack claims %+v", ack)
	}
	if strings.Contains(ack.Htu, "?") || !strings.HasSuffix(ack.Htu, "/imports/imp%201/ack") {
		t.Fatalf("ack htu %q", ack.Htu)
	}
	_, me := decodeProof(t, proofs["/me"])
	sum := sha256.Sum256([]byte("acc1"))
	if me.Ath != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatalf("me ath %q", me.Ath)
	}
	if me.Htm != "GET" || me.Htu != server.URL+"/me" {
		t.Fatalf("me claims %+v", me)
	}
}

func TestParallelRequestsRefreshOnce(t *testing.T) {
	var mu sync.Mutex
	refreshCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			body := decodeBody(t, r)
			if body["grant_type"] != "refresh_token" || body["refresh_token"] != "ref1" {
				t.Errorf("refresh body %v", body)
			}
			mu.Lock()
			refreshCalls++
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			writeJSON(w, 200, `{"success":true,"data":{"access_token":"acc2","refresh_token":"ref2","expires_in":600,"account":{"id":7,"name":"tester","device_id":"dev-7"}}}`)
		case "/me":
			if r.Header.Get("Authorization") != "DPoP acc2" {
				t.Errorf("me authorization %q", r.Header.Get("Authorization"))
			}
			writeJSON(w, 200, `{"success":true,"data":{"id":7,"name":"tester","device_id":"dev-7"}}`)
		default:
			writeJSON(w, 404, `{"success":false}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(-time.Minute))

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.me(context.Background())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if refreshCalls != 1 {
		t.Fatalf("refresh calls %d", refreshCalls)
	}
}

func TestMeClearsInvalidAuthButKeepsStateOffline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 401, `{"success":false,"message":"token is invalid"}`)
	}))
	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if _, err := s.me(context.Background()); err == nil {
		t.Fatal("me with a 401 succeeded")
	}
	s.mu.Lock()
	if s.state.AccessToken != "" || s.state.RefreshToken != "" || (s.state.Account != Account{}) {
		t.Fatalf("state after 401: %+v", s.state)
	}
	if s.state.DPoPKey == "" {
		t.Fatal("401 discarded the DPoP key")
	}
	s.mu.Unlock()

	offline := testSDK("http://127.0.0.1:1")
	seed(t, offline, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if _, err := offline.me(context.Background()); err == nil {
		t.Fatal("me against an unreachable server succeeded")
	}
	offline.mu.Lock()
	defer offline.mu.Unlock()
	if offline.state.AccessToken != "acc1" || offline.state.RefreshToken != "ref1" {
		t.Fatalf("offline me cleared state: %+v", offline.state)
	}
	server.Close()
}

func TestLogoutClearsStorageOffline(t *testing.T) {
	s := testSDK("http://127.0.0.1:1")
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if err := s.logout(context.Background()); err == nil {
		t.Fatal("offline logout reported the revoke as confirmed")
	}
	if data, ok, _ := s.store.Load(); ok || len(data) != 0 {
		t.Fatalf("storage after logout %q", data)
	}
	if got := s.current(); got != (Account{}) {
		t.Fatalf("account after logout %+v", got)
	}
}

func TestClaimCompleteAndAck(t *testing.T) {
	var mu sync.Mutex
	completeBodies := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "DPoP acc1" {
			t.Errorf("%s authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/imports/imp-a/claim":
			writeJSON(w, 200, `{"success":true,"data":{"id":"g1","token_id":3,"user_id":9,"name":"grp","group":"default"}}`)
		case "/imports/imp-a/complete":
			mu.Lock()
			completeBodies = append(completeBodies, decodeBody(t, r))
			mu.Unlock()
			writeJSON(w, 200, `{"success":true}`)
		default:
			writeJSON(w, 404, `{"success":false}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	grant, err := s.claim(context.Background(), "imp-a")
	if err != nil {
		t.Fatal(err)
	}
	if grant != (Grant{DeviceID: "dev-7", ID: "g1", TokenID: 3, UserID: 9, Name: "grp", Group: "default"}) {
		t.Fatalf("grant %+v", grant)
	}
	if err := s.complete(context.Background(), "imp-a", "done"); err == nil {
		t.Fatal("complete accepted an unknown status")
	}
	if err := s.complete(context.Background(), "imp-a", "failed"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(completeBodies) != 1 || completeBodies[0]["status"] != "failed" {
		t.Fatalf("complete bodies %v", completeBodies)
	}
}

func TestImportedKeySurvivesRestartAndSignsGrant(t *testing.T) {
	const testKey = "sk-fake-import-1234"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/imports/job/claim":
			if decodeBody(t, req)["include_key"] != true {
				t.Error("missing key import request")
			}
			writeJSON(w, 200, `{"success":true,"data":{"id":"grant","token_id":3,"user_id":7,"name":"demo","api_key":"`+testKey+`"}}`)
		case "/grants/grant/token":
			mac := hmac.New(sha256.New, []byte(testKey))
			mac.Write([]byte(req.Header.Get("DPoP")))
			if req.Header.Get("X-Jianmu-Key-Proof") != base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) {
				t.Error("missing or incorrect per-request key proof")
			}
			writeJSON(w, 200, `{"success":true,"data":{"access_token":"relay-demo","expires_in":600}}`)
		case "/logout":
			writeJSON(w, 200, `{"success":true}`)
		default:
			t.Errorf("unexpected request %s", req.URL.Path)
		}
	}))
	defer server.Close()
	client := testSDK(server.URL)
	seed(t, client, "acc1", "ref1", time.Now().Add(time.Hour))
	ctx := context.Background()
	grant, err := client.claim(ctx, "job")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(grant)
	if err != nil || strings.Contains(string(payload), testKey) {
		t.Fatal("provider grant must not expose the secret")
	}
	restarted := testSDK(server.URL)
	restarted.store = client.store
	if restarted.maskedImportKey(grant.ID) != "sk-f…1234" {
		t.Fatal("missing masked API key after restart")
	}
	relay, _ := http.NewRequest(http.MethodPost, "https://api.toporeduce.cn/v1/responses", nil)
	if err := restarted.signRelay(ctx, relay, grant.ID); err != nil {
		t.Fatal(err)
	}
	if relay.Header.Get("Authorization") != "DPoP relay-demo" || relay.Header.Get("X-Jianmu-Key-Proof") != "" {
		t.Fatal("unexpected model request authorization")
	}
	if err := restarted.logout(ctx); err != nil || restarted.maskedImportKey(grant.ID) != "" {
		t.Fatal("logout did not remove the imported key")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeResponse(req *http.Request, body string) *http.Response {
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func TestSignRelayOfficialHostAndGrantCache(t *testing.T) {
	var mu sync.Mutex
	grantFetches := 0
	s := testSDK("https://api.toporeduce.cn/api/jianmu/v1")
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	s.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == "/api/jianmu/v1/grants/g1/token":
			mu.Lock()
			grantFetches++
			mu.Unlock()
			if r.Header.Get("Authorization") != "DPoP acc1" {
				t.Errorf("grant token authorization %q", r.Header.Get("Authorization"))
			}
			return fakeResponse(r, `{"success":true,"data":{"access_token":"grant-acc","expires_in":600}}`), nil
		case r.URL.Host == "api.toporeduce.cn":
			return fakeResponse(r, `{"success":true}`), nil
		default:
			t.Errorf("unexpected transport request %s", r.URL)
			return fakeResponse(r, `{"success":false}`), nil
		}
	})}

	relay, err := http.NewRequest(http.MethodPost, "https://api.toporeduce.cn/v1/messages?trace=1", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.signRelay(context.Background(), relay, "g1"); err != nil {
		t.Fatal(err)
	}
	if got := relay.Header.Get("Authorization"); got != "DPoP grant-acc" {
		t.Fatalf("relay authorization %q", got)
	}
	_, claims := decodeProof(t, relay.Header.Get("DPoP"))
	sum := sha256.Sum256([]byte("grant-acc"))
	if claims.Ath != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatalf("relay ath %q", claims.Ath)
	}
	if claims.Htu != "https://api.toporeduce.cn/v1/messages" {
		t.Fatalf("relay htu %q", claims.Htu)
	}
	if claims.Htm != "POST" {
		t.Fatalf("relay htm %q", claims.Htm)
	}

	again, _ := http.NewRequest(http.MethodGet, "https://api.toporeduce.cn/v1/messages", nil)
	if err := s.signRelay(context.Background(), again, "g1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if grantFetches != 1 {
		t.Errorf("grant token fetched %d times", grantFetches)
	}
	mu.Unlock()

	other, _ := http.NewRequest(http.MethodPost, "https://example.com/v1/messages", nil)
	if err := s.signRelay(context.Background(), other, "g1"); err == nil {
		t.Fatal("signed a request for another host")
	}
	if other.Header.Get("Authorization") != "" || other.Header.Get("DPoP") != "" {
		t.Fatal("a refused request was modified")
	}
}
