package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

const (
	googleTokenURL = "https://oauth2.googleapis.com/token"
	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"

	// Antigravity OAuth credentials (shared across CLIProxyAPI ecosystem - public in open-source code)
	antigravityClientID     = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	antigravityClientSecret = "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"
)

var ErrLoginCancelled = errors.New("login cancelled")

type LoginStatus struct {
	AuthURL           string
	BrowserOpenFailed bool
}

type loginSession struct {
	authURL           string
	browserOpenFailed bool
	listener          net.Listener
	server            *http.Server
	done              chan struct{}
	result            *config.TokenFile
	err               error
	finishOnce        sync.Once
}

var (
	loginMu     sync.Mutex
	activeLogin *loginSession
)

// LoginFlow runs the full OAuth flow synchronously and returns the saved token.
func LoginFlow() (*config.TokenFile, error) {
	if _, err := StartLogin(); err != nil {
		return nil, err
	}

	for {
		token, done, err := PollLogin()
		if done {
			return token, err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// StartLogin begins the OAuth flow: it binds a local callback server,
// builds the authorization URL, and tries to open it in the browser.
func StartLogin() (LoginStatus, error) {
	loginMu.Lock()
	if activeLogin != nil && activeLogin.isDone() {
		activeLogin = nil
	}
	if activeLogin != nil {
		status := LoginStatus{
			AuthURL:           activeLogin.authURL,
			BrowserOpenFailed: activeLogin.browserOpenFailed,
		}
		loginMu.Unlock()
		return status, nil
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		loginMu.Unlock()
		return LoginStatus{}, fmt.Errorf("failed to start local server: %w", err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d", port)
	authURL := buildAuthURL(redirectURI)

	session := &loginSession{
		authURL:  authURL,
		listener: listener,
		done:     make(chan struct{}),
	}

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			code := r.URL.Query().Get("code")
			if code == "" {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte("Authentication failed! No code received."))
				session.finish(nil, fmt.Errorf("no code received"))
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("Authentication successful! You can close this window now."))
			go func() {
				token, err := exchangeCodeForToken(code, redirectURI)
				session.finish(token, err)
			}()
		}),
	}
	session.server = server
	activeLogin = session
	loginMu.Unlock()

	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			session.finish(nil, err)
		}
	}()

	if err := openBrowser(session.authURL); err != nil {
		session.browserOpenFailed = true
		fmt.Fprintf(os.Stderr, "failed to open browser automatically: %v\n", err)
		fmt.Fprintf(os.Stderr, "open this URL manually to continue login:\n%s\n", session.authURL)
	}

	go func() {
		select {
		case <-time.After(5 * time.Minute):
			session.finish(nil, fmt.Errorf("authentication timed out; open %s", session.authURL))
		case <-session.done:
		}
	}()

	return LoginStatus{
		AuthURL:           session.authURL,
		BrowserOpenFailed: session.browserOpenFailed,
	}, nil
}

// PollLogin reports whether the active login session finished.
func PollLogin() (*config.TokenFile, bool, error) {
	loginMu.Lock()
	session := activeLogin
	if session == nil {
		loginMu.Unlock()
		return nil, true, ErrLoginCancelled
	}
	if !session.isDone() {
		loginMu.Unlock()
		return nil, false, nil
	}
	activeLogin = nil
	loginMu.Unlock()
	return session.result, true, session.err
}

// CancelLogin aborts the active login session, if any.
func CancelLogin() error {
	loginMu.Lock()
	session := activeLogin
	activeLogin = nil
	loginMu.Unlock()
	if session == nil {
		return nil
	}
	session.finish(nil, ErrLoginCancelled)
	return nil
}

func (s *loginSession) isDone() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *loginSession) finish(token *config.TokenFile, err error) {
	s.finishOnce.Do(func() {
		s.result = token
		s.err = err
		if s.server != nil {
			shutdownServer(s.server)
		}
		if s.listener != nil {
			_ = s.listener.Close()
		}
		close(s.done)
	})
}

func buildAuthURL(redirectURI string) string {
	params := url.Values{}
	params.Set("client_id", antigravityClientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("access_type", "offline")
	params.Set("prompt", "consent")
	params.Set("scope", strings.Join([]string{
		"https://www.googleapis.com/auth/cloud-platform",
		"https://www.googleapis.com/auth/userinfo.email",
		"https://www.googleapis.com/auth/userinfo.profile",
		"https://www.googleapis.com/auth/cclog",
		"https://www.googleapis.com/auth/experimentsandconfigs",
		"openid",
	}, " "))

	return googleAuthURL + "?" + params.Encode()
}

func exchangeCodeForToken(code, redirectURI string) (*config.TokenFile, error) {
	data := url.Values{}
	data.Set("client_id", antigravityClientID)
	data.Set("client_secret", antigravityClientSecret)
	data.Set("code", code)
	data.Set("grant_type", "authorization_code")
	data.Set("redirect_uri", redirectURI)

	req, err := http.NewRequest("POST", googleTokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("failed to create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute token request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("token exchange failed with status %d: %s", resp.StatusCode, string(body))
	}

	type TokenExchangeResponse struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
		TokenType    string `json:"token_type"`
	}

	var tokenResp TokenExchangeResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("failed to decode token response: %w", err)
	}

	newExpiry := time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)

	tokenFile := &config.TokenFile{
		AccessToken:  tokenResp.AccessToken,
		RefreshToken: tokenResp.RefreshToken,
		ExpiresIn:    tokenResp.ExpiresIn,
		Expired:      newExpiry.Format(time.RFC3339),
		Type:         tokenResp.TokenType,
	}

	FetchUserEmail(tokenFile)

	configDir, err := config.EnsureConfigDir()
	if err != nil {
		return nil, err
	}

	tokenFile.FilePath = filepath.Join(configDir, fmt.Sprintf("antigravity_token_%s.json", config.SanitizeEmail(tokenFile.Email)))
	tokenFile.Key = tokenFile.FilePath
	if err := config.SaveToken(tokenFile); err != nil {
		return nil, fmt.Errorf("failed to save token: %w", err)
	}

	return tokenFile, nil
}

func shutdownServer(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		return fmt.Errorf("unsupported OS for auto-open: %s", runtime.GOOS)
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	return nil
}

// OpenBrowserURL opens the given URL in the default browser.
func OpenBrowserURL(url string) error {
	return openBrowser(url)
}
