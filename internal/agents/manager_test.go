package agents

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/gitea"
	"github.com/jeeinn/matea/internal/store"
)

func newTestManager(t *testing.T, handler http.HandlerFunc) *Manager {
	t.Helper()
	tmpDB, err := os.CreateTemp("", "agent-mgr-test-*.db")
	require.NoError(t, err)
	tmpDB.Close()

	db, err := store.Open(tmpDB.Name())
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Close()
		os.Remove(tmpDB.Name())
	})

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	cfg := &config.GiteaConfig{URL: server.URL, AdminToken: "admin-token", AutoProvision: true}
	return NewManager(db, cfg)
}

func TestEnsureGiteaAccountCreatesMissingUser(t *testing.T) {
	var created bool
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/agent-bot":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/users":
			created = true
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 1, Login: "agent-bot"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "new-token-sha1"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	token, managed, err := mgr.EnsureGiteaAccount("agent-bot", "", false)
	require.NoError(t, err)
	assert.True(t, created)
	assert.True(t, managed)
	assert.Equal(t, "new-token-sha1", token)
}

func TestEnsureGiteaAccountKeepsValidToken(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/agent-bot":
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 1, Login: "agent-bot"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
			if r.Header.Get("Authorization") == "token valid-token" {
				json.NewEncoder(w).Encode(gitea.CurrentUser{ID: 1, Login: "agent-bot"})
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	token, managed, err := mgr.EnsureGiteaAccount("agent-bot", "valid-token", false)
	require.NoError(t, err)
	assert.True(t, managed)
	assert.Equal(t, "valid-token", token)
}

func TestEnsureGiteaAccountRefreshesInvalidToken(t *testing.T) {
	var passwordReset bool
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/agent-bot":
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 1, Login: "agent-bot"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/admin/users/agent-bot":
			passwordReset = true
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 1, Login: "agent-bot"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "refreshed-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	// Pre-create a managed agent so the account can be refreshed
	agent := &store.Agent{
		Name:           "bot-agent",
		GiteaUsername:  "agent-bot",
		GiteaToken:     "stale-localhost-token",
		Role:           store.RoleAnalyze,
		Status:         "active",
		Provider:       "deepseek",
		Model:          "deepseek-v4-flash",
		ManagedByMatea: true, // Mark as managed
	}
	require.NoError(t, mgr.db.CreateAgent(agent))

	token, managed, err := mgr.EnsureGiteaAccount("agent-bot", "stale-localhost-token", false)
	require.NoError(t, err)
	assert.True(t, passwordReset)
	assert.True(t, managed)
	assert.Equal(t, "refreshed-token", token)
}

func TestUpdateAgentProvisionsGiteaUser(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/issue-analyze":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/users":
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 2, Login: "issue-analyze"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "remote-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	agent := &store.Agent{
		Name:            "issue分析",
		GiteaUsername:   "issue-analyze",
		GiteaToken:      "old-localhost-token",
		Provider:        "deepseek",
		Model:           "deepseek-v4-flash",
		MaxOutputTokens: 2048,
		MaxInputTokens:  8192,
		Role:            store.RoleAnalyze,
		Status:          "active",
	}
	require.NoError(t, mgr.db.CreateAgent(agent))

	require.NoError(t, mgr.UpdateAgent(agent, false))

	got, err := mgr.db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Equal(t, "remote-token", got.GiteaToken)
}

// TestEnsureGiteaAccount_PreventAccountTakeover tests that existing non-Matea accounts cannot be taken over
func TestEnsureGiteaAccount_PreventAccountTakeover(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/real-person":
			// Return existing user
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 999, Login: "real-person"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
			// Token validation fails
			w.WriteHeader(http.StatusUnauthorized)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	// Attempt to create account for existing non-managed user
	_, _, err := mgr.EnsureGiteaAccount("real-person", "", false)

	// Should fail with clear error message
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already exists and is not managed by Matea")
	assert.Contains(t, err.Error(), "choose a different username")
}

// TestEnsureGiteaAccount_ExplicitTakeover tests that takeOver=true hands an
// existing non-Matea-managed account to Matea (password reset + fresh token).
func TestEnsureGiteaAccount_ExplicitTakeover(t *testing.T) {
	var passwordReset bool
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/ai-coder":
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 42, Login: "ai-coder"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/admin/users/ai-coder":
			passwordReset = true
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 42, Login: "ai-coder"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "taken-over-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	// No managed agent record for "ai-coder" — takeover requires the explicit flag.
	token, managed, err := mgr.EnsureGiteaAccount("ai-coder", "", true)
	require.NoError(t, err)
	assert.True(t, passwordReset, "takeover must reset the password via Admin API")
	assert.True(t, managed)
	assert.Equal(t, "taken-over-token", token)
}

// TestCreateAgent_TakeOverMarksManaged tests that creating an agent with
// take_over_gitea_user for an existing unmanaged account marks it managed.
func TestCreateAgent_TakeOverMarksManaged(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/ai-coder":
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 43, Login: "ai-coder"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/admin/users/ai-coder":
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 43, Login: "ai-coder"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "agent-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	agent, err := mgr.CreateAgent(CreateAgentRequest{
		Name:              "coder",
		GiteaUsername:     "ai-coder",
		Role:              store.RoleCoder,
		Provider:          "deepseek",
		Model:             "deepseek-v4-flash",
		TakeOverGiteaUser: true,
	})
	require.NoError(t, err)
	assert.True(t, agent.ManagedByMatea, "taken-over account must be marked managed")
	assert.Equal(t, "agent-token", agent.GiteaToken)
}

// TestEnsureGiteaAccount_AllowManagedAccountRefresh tests that Matea-managed accounts can be refreshed
func TestEnsureGiteaAccount_AllowManagedAccountRefresh(t *testing.T) {
	var passwordReset bool
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/matea-test":
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 2, Login: "matea-test"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/admin/users/matea-test":
			passwordReset = true
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 2, Login: "matea-test"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "new-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	// Create a Matea-managed agent first
	agent := &store.Agent{
		Name:           "test-agent",
		GiteaUsername:  "matea-test",
		GiteaToken:     "old-token",
		Role:           store.RoleAnalyze,
		Status:         "active",
		Provider:       "deepseek",
		Model:          "deepseek-v4-flash",
		ManagedByMatea: true, // Key: marked as managed
	}
	err := mgr.db.CreateAgent(agent)
	require.NoError(t, err)

	// Attempt to refresh the account (token invalid)
	newToken, managed, err := mgr.EnsureGiteaAccount("matea-test", "invalid-token", false)

	// Should succeed because it's managed by Matea
	require.NoError(t, err)
	assert.True(t, managed)
	assert.NotEmpty(t, newToken)
	assert.True(t, passwordReset, "Password should be reset for managed account")
}

// TestCreateAgent_MarksNewAccountsAsManaged tests that new agents are marked as managed
func TestCreateAgent_MarksNewAccountsAsManaged(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/matea-analyst":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/users":
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 3, Login: "matea-analyst"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "agent-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	// Create a new agent
	req := CreateAgentRequest{
		Name:          "new-agent",
		GiteaUsername: "matea-analyst",
		Role:          store.RoleAnalyze,
		Provider:      "deepseek",
		Model:         "deepseek-v4-flash",
	}

	agent, err := mgr.CreateAgent(req)
	require.NoError(t, err)

	// Verify the agent is marked as managed
	assert.True(t, agent.ManagedByMatea, "New agent should be marked as managed by Matea")

	// Verify it was saved to DB correctly
	savedAgent, err := mgr.db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.True(t, savedAgent.ManagedByMatea, "Saved agent should retain managed flag")
}

// TestCreateAgent_SkipsProvisionWhenDisabled verifies that with
// gitea.auto_provision=false, Matea never calls the Gitea Admin API and the
// agent is created with no token and not marked as managed by Matea.
func TestCreateAgent_SkipsProvisionWhenDisabled(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("Gitea API must not be called when auto_provision is disabled: %s %s", r.Method, r.URL.Path)
	})
	mgr.cfg.AutoProvision = false

	req := CreateAgentRequest{
		Name:          "no-prov-agent",
		GiteaUsername: "no-prov",
		Role:          store.RoleAnalyze,
		Provider:      "deepseek",
		Model:         "deepseek-v4-flash",
	}

	agent, err := mgr.CreateAgent(req)
	require.NoError(t, err)
	assert.False(t, agent.ManagedByMatea, "agent must not be marked managed when provisioning disabled")
	assert.Empty(t, agent.GiteaToken, "no token should be set when provisioning disabled")

	saved, err := mgr.db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Empty(t, saved.GiteaToken)
}

// TestUpdateAgent_SkipsProvisionWhenDisabled verifies that an existing agent's
// token is preserved (not refreshed) when auto_provision is disabled.
func TestUpdateAgent_SkipsProvisionWhenDisabled(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("Gitea API must not be called when auto_provision is disabled: %s %s", r.Method, r.URL.Path)
	})
	mgr.cfg.AutoProvision = false

	agent := &store.Agent{
		Name:          "keep-token-agent",
		GiteaUsername: "keep-token",
		GiteaToken:    "manual-token",
		Role:          store.RoleAnalyze,
		Status:        "active",
		Provider:      "deepseek",
		Model:         "deepseek-v4-flash",
	}
	require.NoError(t, mgr.db.CreateAgent(agent))

	require.NoError(t, mgr.UpdateAgent(agent, false))

	got, err := mgr.db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Equal(t, "manual-token", got.GiteaToken, "existing token must be preserved when provisioning disabled")
}

// TestCreateAgent_WorkbenchOnlySkipsGiteaEvenWhenAutoProvisionOn verifies that
// empty gitea_username creates pure workbench agents without calling Gitea API.
func TestCreateAgent_WorkbenchOnlySkipsGiteaEvenWhenAutoProvisionOn(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("Gitea API must not be called for workbench-only agent: %s %s", r.Method, r.URL.Path)
	})
	reg := NewRegistry()
	mgr.SetRegistry(reg)

	a1, err := mgr.CreateAgent(CreateAgentRequest{
		Name:          "wb-analyst",
		GiteaUsername: "",
		Role:          store.RoleAnalyze,
		Provider:      "deepseek",
		Model:         "deepseek-v4-flash",
	})
	require.NoError(t, err)
	assert.Empty(t, a1.GiteaUsername)
	assert.Empty(t, a1.GiteaToken)
	assert.False(t, a1.ManagedByMatea)

	// 第二个空 GiteaUsername（带空格）也应创建成功且不触发 Gitea 调用
	a2, err := mgr.CreateAgent(CreateAgentRequest{
		Name:          "wb-coder",
		GiteaUsername: "   ",
		Role:          store.RoleCoder,
		Provider:      "deepseek",
		Model:         "deepseek-v4-flash",
	})
	require.NoError(t, err)
	assert.Empty(t, a2.GiteaUsername)
	assert.NotEqual(t, a1.ID, a2.ID)

	assert.NotNil(t, reg.GetByID(a1.ID))
	assert.NotNil(t, reg.GetByID(a2.ID))
	assert.Nil(t, reg.GetByGiteaUsername(""))
}

// TestUpdateAgent_BindAndUnbindGiteaUsername verifies updating a workbench-only
// agent without Gitea, later binding a Gitea account, and unbinding it again.
func TestUpdateAgent_BindAndUnbindGiteaUsername(t *testing.T) {
	var giteaCalls int
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		giteaCalls++
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/late-bot":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/users":
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.UserResponse{ID: 77, Login: "late-bot"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "late-bot-token"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})
	reg := NewRegistry()
	mgr.SetRegistry(reg)

	agent, err := mgr.CreateAgent(CreateAgentRequest{
		Name:     "wb-agent",
		Role:     store.RoleAnalyze,
		Provider: "deepseek",
		Model:    "deepseek-v4-flash",
	})
	require.NoError(t, err)
	assert.Equal(t, 0, giteaCalls)

	// 1. 纯工作台状态下更新名称：仍不调用 Gitea
	agent.Name = "wb-agent-v2"
	require.NoError(t, mgr.UpdateAgent(agent, false))
	assert.Equal(t, 0, giteaCalls)

	// 2. 补绑 Gitea 账号：触发 EnsureGiteaAccount 并落库 + 刷新注册表
	agent.GiteaUsername = "late-bot"
	require.NoError(t, mgr.UpdateAgent(agent, false))
	assert.Greater(t, giteaCalls, 0)
	got, err := mgr.db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Equal(t, "late-bot", got.GiteaUsername)
	assert.Equal(t, "late-bot-token", got.GiteaToken)
	assert.True(t, got.ManagedByMatea)
	require.NotNil(t, reg.GetByGiteaUsername("late-bot"))

	// 3. 解绑 Gitea 账号：不再调用 Gitea，清掉 token 和注册表旧键
	callsBeforeUnbind := giteaCalls
	agent.GiteaUsername = ""
	require.NoError(t, mgr.UpdateAgent(agent, false))
	assert.Equal(t, callsBeforeUnbind, giteaCalls)
	got, err = mgr.db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Empty(t, got.GiteaUsername)
	assert.Empty(t, got.GiteaToken)
	assert.False(t, got.ManagedByMatea)
	assert.Nil(t, reg.GetByGiteaUsername("late-bot"))
	assert.NotNil(t, reg.GetByID(agent.ID))
}

func TestAddCollaboratorToRepos_EmptyUsernameNoOp(t *testing.T) {
	mgr := newTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("Gitea API must not be called when username is empty: %s %s", r.Method, r.URL.Path)
	})
	assert.Nil(t, mgr.AddCollaboratorToRepos("", []string{"acme/app"}))
	assert.Nil(t, mgr.AddCollaboratorToRepos("   ", []string{"acme/app"}))
}
