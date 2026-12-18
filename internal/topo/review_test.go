package topo

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAckBeforeLoginKeepsDPoPKeyForStart(t *testing.T) {
	var mu sync.Mutex
	ackProof, startProof := "", ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		switch r.URL.Path {
		case "/imports/imp/ack":
			ackProof = r.Header.Get("DPoP")
		case "/device/authorize":
			startProof = r.Header.Get("DPoP")
		}
		mu.Unlock()
		switch r.URL.Path {
		case "/imports/imp/ack":
			if r.Header.Get("Authorization") != "" {
				t.Error("ack sent an access token")
			}
			writeJSON(w, 200, `{"success":true}`)
		case "/device/authorize":
			writeJSON(w, 200, `{"success":true,"data":{"device_code":"dc","verification_uri_complete":"https://api.toporeduce.cn/jianmu/authorize?code=dc"}}`)
		default:
			writeJSON(w, 404, `{"success":false}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	if err := s.ack(context.Background(), "imp"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	persisted := s.state.DPoPKey
	s.mu.Unlock()
	if persisted == "" {
		t.Fatal("ack did not persist a DPoP key")
	}
	restarted := testSDK(server.URL)
	restarted.store = s.store
	if _, err := restarted.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	ackHead, before := decodeProof(t, ackProof)
	startHead, after := decodeProof(t, startProof)
	if before.Jti == "" || after.Jti == "" {
		t.Fatal("missing proofs")
	}
	if startHead.JWK.X == "" || startHead.JWK.X != ackHead.JWK.X || startHead.JWK.Y != ackHead.JWK.Y {
		t.Fatal("start used a different DPoP key than the pre-login ack")
	}
	restarted.mu.Lock()
	defer restarted.mu.Unlock()
	if restarted.state.DPoPKey != persisted {
		t.Fatal("start replaced the persisted DPoP key")
	}
}

func TestStartRejectsForeignVerificationURL(t *testing.T) {
	for _, raw := range []string{
		"https://evil.example/jianmu/authorize?code=x",
		"https://api.toporeduce.cn/jianmu/authorize",
		"https://api.toporeduce.cn/other/authorize?code=x",
		"http://api.toporeduce.cn/jianmu/authorize?code=x",
	} {
		s := testSDK("http://127.0.0.1:1")
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, `{"success":true,"data":{"device_code":"dc","verification_uri_complete":"`+raw+`"}}`)
		}))
		s.baseURL = server.URL
		if _, err := s.start(context.Background()); err == nil {
			t.Errorf("accepted verification URL %q", raw)
		}
		server.Close()
	}
}

func TestMeDoesNotFollowRedirects(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		writeJSON(w, 200, `{"success":true,"data":{"id":1,"name":"stolen"}}`)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/me", http.StatusFound)
	}))
	defer source.Close()

	s := testSDK(source.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if _, err := s.me(context.Background()); err == nil {
		t.Fatal("me followed a redirect")
	}
	if targetHits != 0 {
		t.Fatalf("redirect target was called %d times", targetHits)
	}
}

func TestKeychainAddKeepsBlobOffArguments(t *testing.T) {
	blob := []byte(`{"refresh_token":"secret-value"}`)
	args := keychainAddArgs()
	for _, arg := range args {
		if strings.Contains(arg, "secret-value") || strings.Contains(arg, string(blob)) {
			t.Fatalf("argument contains the secret: %q", arg)
		}
	}
	input := keychainAddInput("service", "account", blob)
	if !strings.Contains(input, base64.StdEncoding.EncodeToString(blob)) {
		t.Fatal("stdin input does not carry the base64 blob")
	}
	if strings.Contains(input, "secret-value") {
		t.Fatal("stdin input carries the raw blob")
	}
}

func TestPollStopsOnCancel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/device/authorize":
			writeJSON(w, 200, `{"success":true,"data":{"device_code":"dc","verification_uri_complete":"https://api.toporeduce.cn/jianmu/authorize?code=dc"}}`)
		default:
			writeJSON(w, 200, `{"success":true,"data":{"pending":true}}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	if _, err := s.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := s.poll(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("poll returned %v", err)
	}
}

func TestLogoutRevokesThenClears(t *testing.T) {
	var mu sync.Mutex
	logoutCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logout" {
			mu.Lock()
			logoutCalls++
			mu.Unlock()
			if r.Header.Get("Authorization") != "DPoP acc1" {
				t.Errorf("logout authorization %q", r.Header.Get("Authorization"))
			}
			writeJSON(w, 200, `{"success":true}`)
			return
		}
		writeJSON(w, 404, `{"success":false}`)
	}))
	defer server.Close()

	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if err := s.logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if logoutCalls != 1 {
		t.Fatalf("logout calls %d", logoutCalls)
	}
	if data, ok, _ := s.store.Load(); ok || len(data) != 0 {
		t.Fatalf("storage after logout %q", data)
	}
}

func TestRetryAfter401ReusesRefreshedToken(t *testing.T) {
	var mu sync.Mutex
	refreshes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			mu.Lock()
			refreshes++
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			writeJSON(w, 200, `{"success":true,"data":{"access_token":"acc2","refresh_token":"ref2","expires_in":600,"account":{"id":7,"name":"tester","device_id":"dev-7"}}}`)
		case "/me":
			if r.Header.Get("Authorization") == "DPoP acc2" {
				writeJSON(w, 200, `{"success":true,"data":{"id":7,"name":"tester","device_id":"dev-7"}}`)
				return
			}
			writeJSON(w, 401, `{"success":false,"message":"expired"}`)
		default:
			writeJSON(w, 404, `{"success":false}`)
		}
	}))
	defer server.Close()

	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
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
	if refreshes != 1 {
		t.Fatalf("refresh calls %d", refreshes)
	}
}

func TestLogoutWithoutSignInIsNil(t *testing.T) {
	s := testSDK("http://127.0.0.1:1")
	if err := s.logout(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutUnconfirmedKeepsLocalClear(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 500, `{"success":false,"message":"unavailable"}`)
	}))
	defer server.Close()
	s := testSDK(server.URL)
	seed(t, s, "acc1", "ref1", time.Now().Add(10*time.Minute))
	if err := s.logout(context.Background()); err == nil {
		t.Fatal("logout reported a failed revoke as confirmed")
	}
	if data, ok, _ := s.store.Load(); ok || len(data) != 0 {
		t.Fatalf("storage after logout %q", data)
	}
}
