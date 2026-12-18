// Package topo is the desktop client for the Jianmu import service.
package topo

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	baseURL     = "https://api.toporeduce.cn/api/jianmu/v1"
	tokenSkew   = 60 * time.Second
	requestTime = 30 * time.Second
)

// DeviceID is assigned by the server.
type Account struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	DeviceID string `json:"device_id"`
}

type Balance struct {
	Wallet    string `json:"wallet"`
	WalletLow bool   `json:"wallet_low"`
	Plan      string `json:"plan"`
	PlanLow   bool   `json:"plan_low"`
}

type Profile struct {
	Account
	Balance *Balance `json:"balance,omitempty"`
}

type Grant struct {
	DeviceID string `json:"device_id"`
	ID       string `json:"id"`
	TokenID  int    `json:"token_id"`
	UserID   int    `json:"user_id"`
	Name     string `json:"name"`
	Group    string `json:"group"`
}

var (
	errNotSignedIn  = errors.New("topo: not signed in")
	errUnauthorized = errors.New("topo: authorization is no longer valid")
)

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("topo: HTTP %d", e.Status)
	}
	return "topo: " + e.Message
}

func isUnauthorized(err error) bool {
	if errors.Is(err, errUnauthorized) {
		return true
	}
	var e *apiError
	return errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

type envelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type tokenData struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	ExpiresIn    int     `json:"expires_in"`
	Account      Account `json:"account"`
}

type persistState struct {
	ImportKeys   map[string]string `json:"import_keys,omitempty"`
	DPoPKey      string            `json:"dpop_key"`
	AccessToken  string            `json:"access_token"`
	RefreshToken string            `json:"refresh_token"`
	ExpiresAt    int64             `json:"expires_at"`
	Account      Account           `json:"account"`
}

type grantToken struct {
	token     string
	expiresAt time.Time
}

type sdk struct {
	baseURL   string
	http      *http.Client
	store     secretStore
	now       func() time.Time
	pollEvery time.Duration

	mu          sync.Mutex
	loadMu      sync.Mutex
	saveMu      sync.Mutex
	state       persistState
	loaded      bool
	loadErr     error
	pendingCode string
	refreshWait chan struct{}

	grantMu   sync.Mutex
	grants    map[string]grantToken
	grantWait map[string]chan struct{}
}

func newSDK() *sdk {
	return &sdk{
		baseURL:   baseURL,
		http:      newHTTPClient(),
		store:     openSecretStore(),
		now:       time.Now,
		pollEvery: 2 * time.Second,
		grants:    map[string]grantToken{},
		grantWait: map[string]chan struct{}{},
	}
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: requestTime,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

var (
	sharedOnce sync.Once
	shared     *sdk
)

func sharedClient() *sdk {
	sharedOnce.Do(func() {
		if shared == nil {
			shared = newSDK()
		}
	})
	return shared
}

// Start returns the URL the user opens to approve this device.
func Start(ctx context.Context) (authorizationURL string, err error) {
	return sharedClient().start(ctx)
}

// Poll blocks until the device is approved or ctx is done.
func Poll(ctx context.Context) (Account, error) {
	return sharedClient().poll(ctx)
}

func Me(ctx context.Context) (Profile, error) {
	return sharedClient().me(ctx)
}

func Current() Account {
	return sharedClient().current()
}

// Logout clears local state and reports when the server couldn't confirm the revoke.
func Logout(ctx context.Context) error {
	return sharedClient().logout(ctx)
}

// Ack carries a DPoP proof but no access token.
func Ack(ctx context.Context, id string) error {
	return sharedClient().ack(ctx, id)
}

func Claim(ctx context.Context, id string) (Grant, error) {
	return sharedClient().claim(ctx, id)
}

func Complete(ctx context.Context, id, status string) error {
	return sharedClient().complete(ctx, id, status)
}

func SignRelay(ctx context.Context, req *http.Request, grantID string) error {
	return sharedClient().signRelay(ctx, req, grantID)
}

func (s *sdk) start(ctx context.Context) (string, error) {
	if err := s.load(); err != nil {
		return "", err
	}

	name, _ := os.Hostname()
	if name == "" {
		name = "Jianmu Desktop"
	}
	env, status, err := s.call(ctx, http.MethodPost, "/device/authorize", map[string]string{"name": name}, "")
	if err != nil {
		return "", err
	}
	if err := check(env, status); err != nil {
		return "", err
	}
	var data struct {
		DeviceCode              string `json:"device_code"`
		VerificationURIComplete string `json:"verification_uri_complete"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return "", fmt.Errorf("topo: device authorization: %w", err)
	}
	if data.DeviceCode == "" || data.VerificationURIComplete == "" {
		return "", errors.New("topo: device authorization response is incomplete")
	}
	if !verificationURL(data.VerificationURIComplete) {
		return "", errors.New("topo: device authorization returned an unexpected verification URL")
	}
	s.mu.Lock()
	s.pendingCode = data.DeviceCode
	s.mu.Unlock()
	return data.VerificationURIComplete, nil
}

func verificationURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" {
		return false
	}
	return strings.EqualFold(u.Scheme, "https") &&
		strings.EqualFold(u.Host, "api.toporeduce.cn") &&
		u.Path == "/jianmu/authorize" &&
		u.RawQuery != ""
}

func pendingResponse(env *envelope) bool {
	var data struct {
		Pending bool `json:"pending"`
	}
	return json.Unmarshal(env.Data, &data) == nil && data.Pending
}

func (s *sdk) poll(ctx context.Context) (Account, error) {
	if err := s.load(); err != nil {
		return Account{}, err
	}
	for {
		s.mu.Lock()
		code := s.pendingCode
		s.mu.Unlock()
		if code == "" {
			return Account{}, errors.New("topo: no device authorization in progress")
		}
		env, status, err := s.call(ctx, http.MethodPost, "/oauth/token", map[string]string{
			"grant_type":  "device_code",
			"device_code": code,
		}, "")
		if err != nil {
			return Account{}, err
		}
		if status == http.StatusOK && pendingResponse(env) {
			select {
			case <-time.After(s.pollEvery):
			case <-ctx.Done():
				return Account{}, ctx.Err()
			}
			continue
		}
		if err := check(env, status); err != nil {
			return Account{}, err
		}
		var data tokenData
		if err := json.Unmarshal(env.Data, &data); err != nil {
			return Account{}, fmt.Errorf("topo: token response: %w", err)
		}
		if data.AccessToken == "" {
			return Account{}, errors.New("topo: token response has no access token")
		}
		s.mu.Lock()
		s.applyTokenLocked(data)
		s.pendingCode = ""
		account := s.state.Account
		s.mu.Unlock()
		err = s.persist()
		if err != nil {
			return Account{}, err
		}
		return account, nil
	}
}

func (s *sdk) me(ctx context.Context) (Profile, error) {
	var profile Profile
	if err := s.authedCall(ctx, http.MethodGet, "/me", nil, &profile); err != nil {
		return Profile{}, err
	}
	s.mu.Lock()
	previous := s.state.Account
	if previous.ID != profile.ID || previous.DeviceID != profile.DeviceID {
		s.mu.Unlock()
		return Profile{}, errNotSignedIn
	}
	s.mergeAccountLocked(profile.Account)
	s.mu.Unlock()
	if previous != profile.Account {
		return profile, s.persist()
	}
	return profile, nil
}

func (s *sdk) current() Account {
	if err := s.load(); err != nil {
		return Account{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Account
}

func (s *sdk) logout(ctx context.Context) error {
	// A stored value that can't be read still gets cleared below.
	_ = s.load()

	s.mu.Lock()
	signedIn := s.state.AccessToken != "" || s.state.RefreshToken != ""
	s.mu.Unlock()
	var revokeErr error
	if signedIn {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		token, err := s.accessToken(cctx)
		if err != nil {
			if !errors.Is(err, errNotSignedIn) {
				revokeErr = fmt.Errorf("topo: logout was not confirmed: %w", err)
			}
		} else if env, status, err := s.call(cctx, http.MethodPost, "/logout", nil, token); err != nil {
			revokeErr = fmt.Errorf("topo: logout was not confirmed: %w", err)
		} else if err := check(env, status); err != nil {
			revokeErr = fmt.Errorf("topo: logout was not confirmed: %w", err)
		}
		cancel()
	}

	s.mu.Lock()
	s.state = persistState{}
	s.pendingCode = ""
	s.loaded = true
	s.loadErr = nil
	s.mu.Unlock()
	s.grantMu.Lock()
	s.grants = map[string]grantToken{}
	s.grantWait = map[string]chan struct{}{}
	s.grantMu.Unlock()
	return errors.Join(revokeErr, s.store.Delete())
}

func (s *sdk) ack(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("topo: import id is empty")
	}
	env, status, err := s.call(ctx, http.MethodPost, "/imports/"+url.PathEscape(id)+"/ack", nil, "")
	if err != nil {
		return err
	}
	return check(env, status)
}

func (s *sdk) claim(ctx context.Context, id string) (Grant, error) {
	if id == "" {
		return Grant{}, errors.New("topo: import id is empty")
	}
	var result struct {
		Grant
		APIKey string `json:"api_key"`
	}
	if err := s.authedCall(ctx, http.MethodPost, "/imports/"+url.PathEscape(id)+"/claim", map[string]bool{"include_key": true}, &result); err != nil {
		return Grant{}, err
	}
	grant := result.Grant
	account := s.current()
	grant.DeviceID = account.DeviceID
	if result.APIKey != "" {
		if grant.ID == "" || grant.UserID != account.ID || grant.TokenID <= 0 || grant.DeviceID == "" || !strings.HasPrefix(result.APIKey, "sk-") || len(result.APIKey) <= 8 {
			return Grant{}, errors.New("topo: invalid import response")
		}
		if err := s.saveImportKey(grant, result.APIKey); err != nil {
			return Grant{}, err
		}
	}
	return grant, nil
}

func (s *sdk) saveImportKey(grant Grant, key string) error {
	s.mu.Lock()
	if s.state.Account.DeviceID != grant.DeviceID || s.state.Account.ID != grant.UserID {
		s.mu.Unlock()
		return errNotSignedIn
	}
	if s.state.ImportKeys == nil {
		s.state.ImportKeys = make(map[string]string)
	}
	s.state.ImportKeys[grant.ID] = key
	s.mu.Unlock()
	s.grantMu.Lock()
	delete(s.grants, grant.ID)
	s.grantMu.Unlock()
	if err := s.persist(); err != nil {
		return ErrImportKeyStore
	}
	return nil
}

var ErrImportKeyStore = errors.New("topo: cannot save imported API key")

func ImportError(err error) string {
	if errors.Is(err, ErrImportKeyStore) {
		return "无法保存令牌，请检查系统凭据库后重新导入"
	}
	if isUnauthorized(err) || errors.Is(err, errNotSignedIn) {
		return "建木授权已失效，请重新登录后导入"
	}
	var response *apiError
	if errors.As(err, &response) {
		switch response.Message {
		case "建木与网站登录账号不一致", "令牌不可用", "导入任务已失效或已处理":
			return "导入失败：" + response.Message
		}
	}
	return "领取令牌失败，请检查网络后重新导入"
}

func MaskedImportKey(grantID string) string {
	return sharedClient().maskedImportKey(grantID)
}

func (s *sdk) maskedImportKey(grantID string) string {
	if s.load() != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.state.ImportKeys[grantID]
	if len(key) <= 8 || s.state.Account.ID == 0 {
		return ""
	}
	return key[:4] + "…" + key[len(key)-4:]
}

func ForgetImportKey(grantID string) error {
	s := sharedClient()
	if err := s.load(); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.state.ImportKeys, grantID)
	s.mu.Unlock()
	s.grantMu.Lock()
	delete(s.grants, grantID)
	s.grantMu.Unlock()
	return s.persist()
}

func (s *sdk) complete(ctx context.Context, id, status string) error {
	if id == "" {
		return errors.New("topo: import id is empty")
	}
	if status != "complete" && status != "failed" {
		return errors.New(`topo: status must be "complete" or "failed"`)
	}
	return s.authedCall(ctx, http.MethodPost, "/imports/"+url.PathEscape(id)+"/complete", map[string]string{"status": status}, nil)
}

func (s *sdk) signRelay(ctx context.Context, req *http.Request, grantID string) error {
	if req == nil || req.URL == nil {
		return errors.New("topo: relay request has no URL")
	}
	if grantID == "" {
		return errors.New("topo: grant id is empty")
	}
	if !officialHost(req.URL) {
		return fmt.Errorf("topo: refusing to sign relay request for %s", req.URL.Host)
	}
	token, err := s.grantAccess(ctx, grantID)
	if err != nil {
		return err
	}
	proof, err := s.proof(req.Method, htuOf(req.URL), token)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "DPoP "+token)
	req.Header.Set("DPoP", proof)
	return nil
}

func officialHost(u *url.URL) bool {
	return strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Host, "api.toporeduce.cn")
}

func (s *sdk) grantAccess(ctx context.Context, id string) (string, error) {
	for {
		s.grantMu.Lock()
		if entry, ok := s.grants[id]; ok && s.now().Before(entry.expiresAt.Add(-tokenSkew)) {
			s.grantMu.Unlock()
			return entry.token, nil
		}
		if wait, ok := s.grantWait[id]; ok {
			s.grantMu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		wait := make(chan struct{})
		s.grantWait[id] = wait
		s.grantMu.Unlock()

		var data struct {
			AccessToken string `json:"access_token"`
			ExpiresIn   int    `json:"expires_in"`
		}
		err := s.authedCall(ctx, http.MethodPost, "/grants/"+url.PathEscape(id)+"/token", nil, &data)

		s.grantMu.Lock()
		if err == nil && data.AccessToken != "" {
			expires := data.ExpiresIn
			if expires <= 0 {
				expires = 600
			}
			s.grants[id] = grantToken{
				token:     data.AccessToken,
				expiresAt: s.now().Add(time.Duration(expires) * time.Second),
			}
		}
		delete(s.grantWait, id)
		close(wait)
		s.grantMu.Unlock()
		if err != nil {
			return "", err
		}
		if data.AccessToken == "" {
			return "", errors.New("topo: grant token response has no access token")
		}
		return data.AccessToken, nil
	}
}

func (s *sdk) authedCall(ctx context.Context, method, path string, body, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		token, err := s.accessToken(ctx)
		if err != nil {
			return err
		}
		env, status, err := s.call(ctx, method, path, body, token)
		if err != nil {
			// A transport failure says nothing about the stored sign-in.
			return err
		}
		if status == http.StatusUnauthorized {
			if attempt == 0 {
				s.invalidateAccess(token)
				continue
			}
			s.clearAuth()
			return check(env, status)
		}
		if err := check(env, status); err != nil {
			return err
		}
		if out != nil && len(env.Data) > 0 {
			if err := json.Unmarshal(env.Data, out); err != nil {
				return fmt.Errorf("topo: response: %w", err)
			}
		}
		return nil
	}
	return errUnauthorized
}

// accessToken returns a usable access token. Only the first caller refreshes;
// the others wait for that result, so parallel requests share one refresh.
func (s *sdk) accessToken(ctx context.Context) (string, error) {
	for attempt := 0; attempt < 3; attempt++ {
		if err := s.load(); err != nil {
			return "", err
		}
		s.mu.Lock()
		if s.state.AccessToken != "" && s.now().Before(time.Unix(s.state.ExpiresAt, 0).Add(-tokenSkew)) {
			token := s.state.AccessToken
			s.mu.Unlock()
			return token, nil
		}
		refresh := s.state.RefreshToken
		if refresh == "" {
			hadToken := s.state.AccessToken != ""
			s.state.AccessToken = ""
			s.state.ExpiresAt = 0
			s.state.Account = Account{}
			s.state.ImportKeys = nil
			s.mu.Unlock()
			err := s.persist()
			if err != nil {
				return "", err
			}
			if hadToken {
				return "", errUnauthorized
			}
			return "", errNotSignedIn
		}
		if wait := s.refreshWait; wait != nil {
			s.mu.Unlock()
			select {
			case <-wait:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			continue
		}
		wait := make(chan struct{})
		s.refreshWait = wait
		s.mu.Unlock()

		data, err := s.refresh(ctx, refresh)

		s.mu.Lock()
		if err == nil && s.state.RefreshToken == refresh {
			s.applyTokenLocked(data)
		} else if err != nil && isUnauthorized(err) && s.state.RefreshToken == refresh {
			s.state.AccessToken = ""
			s.state.RefreshToken = ""
			s.state.ExpiresAt = 0
			s.state.Account = Account{}
			s.state.ImportKeys = nil
			err = errUnauthorized
		}
		s.refreshWait = nil
		s.mu.Unlock()
		close(wait)
		if saveErr := s.persist(); err == nil && saveErr != nil {
			err = saveErr
		}
		if err != nil {
			return "", err
		}
	}
	return "", errUnauthorized
}

func (s *sdk) refresh(ctx context.Context, token string) (tokenData, error) {
	var data tokenData
	env, status, err := s.call(ctx, http.MethodPost, "/oauth/token", map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": token,
	}, "")
	if err != nil {
		return tokenData{}, err
	}
	if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return tokenData{}, errUnauthorized
	}
	if err := check(env, status); err != nil {
		return tokenData{}, err
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return tokenData{}, fmt.Errorf("topo: refresh response: %w", err)
	}
	if data.AccessToken == "" {
		return tokenData{}, errUnauthorized
	}
	return data, nil
}

func (s *sdk) invalidateAccess(token string) {
	s.mu.Lock()
	if s.state.AccessToken == token {
		s.state.AccessToken = ""
		s.state.ExpiresAt = 0
	}
	s.mu.Unlock()
}

func (s *sdk) clearAuth() {
	s.mu.Lock()
	s.state.AccessToken = ""
	s.state.RefreshToken = ""
	s.state.ExpiresAt = 0
	s.state.Account = Account{}
	s.state.ImportKeys = nil
	s.mu.Unlock()
	_ = s.persist()
}

func (s *sdk) applyTokenLocked(data tokenData) {
	if data.Account.DeviceID != "" && data.Account.DeviceID != s.state.Account.DeviceID {
		s.state.ImportKeys = nil
	}
	s.state.AccessToken = data.AccessToken
	if data.RefreshToken != "" {
		s.state.RefreshToken = data.RefreshToken
	}
	expires := data.ExpiresIn
	if expires <= 0 {
		expires = 600
	}
	s.state.ExpiresAt = s.now().Add(time.Duration(expires) * time.Second).Unix()
	s.mergeAccountLocked(data.Account)
}

func (s *sdk) mergeAccountLocked(account Account) {
	if account.ID != 0 || account.Name != "" {
		s.state.Account.ID = account.ID
		s.state.Account.Name = account.Name
	}
	if account.DeviceID != "" {
		s.state.Account.DeviceID = account.DeviceID
	}
}

func (s *sdk) ensureKeyLocked() error {
	if s.state.DPoPKey != "" {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	s.state.DPoPKey = base64.StdEncoding.EncodeToString(der)
	return nil
}

func (s *sdk) load() error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	s.mu.Lock()
	if s.loaded {
		err := s.loadErr
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	data, ok, err := s.store.Load()
	if err != nil {
		err = fmt.Errorf("topo: read stored sign-in: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = true
	if err != nil {
		s.loadErr = err
		return err
	}
	if ok && len(data) > 0 {
		if err := json.Unmarshal(data, &s.state); err != nil {
			s.loadErr = fmt.Errorf("topo: parse stored sign-in: %w", err)
			return s.loadErr
		}
	}
	return nil
}

// persist writes the current state without holding the state mutex: the
// keystore can prompt or wait on another process.
func (s *sdk) persist() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	data, err := json.Marshal(s.state)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.store.Save(data)
}

func check(env *envelope, status int) error {
	if status >= 200 && status < 300 && env.Success {
		return nil
	}
	message := strings.TrimSpace(env.Message)
	if message == "" {
		message = http.StatusText(status)
	}
	return &apiError{Status: status, Message: message}
}

func (s *sdk) call(ctx context.Context, method, path string, body any, access string) (*envelope, int, error) {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.baseURL, "/")+path, payload)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	proof, err := s.proof(method, htuOf(req.URL), access)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("DPoP", proof)
	if grantID, ok := strings.CutPrefix(path, "/grants/"); ok {
		grantID = strings.TrimSuffix(grantID, "/token")
		s.mu.Lock()
		key := s.state.ImportKeys[grantID]
		s.mu.Unlock()
		if key != "" {
			mac := hmac.New(sha256.New, []byte(key))
			mac.Write([]byte(proof))
			req.Header.Set("X-Jianmu-Key-Proof", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
		}
	}
	if access != "" {
		req.Header.Set("Authorization", "DPoP "+access)
	}

	resp, err := s.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, 0, err
	}
	var env envelope
	if len(data) > 0 {
		if err := json.Unmarshal(data, &env); err != nil {
			return nil, resp.StatusCode, fmt.Errorf("topo: response: %w", err)
		}
	}
	return &env, resp.StatusCode, nil
}

func htuOf(u *url.URL) string {
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + path
}
