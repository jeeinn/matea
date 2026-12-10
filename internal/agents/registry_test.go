package agents

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeeinn/matea/internal/store"
)

func TestRegistryEmptyAndUpdatedGiteaUsername(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "registry.db"))
	require.NoError(t, err)
	defer db.Close()

	wb1 := &store.Agent{Name: "wb-1", GiteaUsername: "", Role: store.RoleAnalyze, Status: "active"}
	wb2 := &store.Agent{Name: "wb-2", GiteaUsername: "", Role: store.RoleCoder, Status: "active"}
	bound := &store.Agent{Name: "gitea-bot", GiteaUsername: "bot-v1", GiteaToken: "tok", Role: store.RoleReview, Status: "active"}
	require.NoError(t, db.CreateAgent(wb1))
	require.NoError(t, db.CreateAgent(wb2))
	require.NoError(t, db.CreateAgent(bound))

	reg := NewRegistry()
	require.NoError(t, reg.LoadFromDB(db))

	// 三个活跃 Agent 均可按 ID 命中，空用户名不进入 byUser
	assert.NotNil(t, reg.GetByID(wb1.ID))
	assert.NotNil(t, reg.GetByID(wb2.ID))
	assert.NotNil(t, reg.GetByID(bound.ID))
	assert.Nil(t, reg.GetByGiteaUsername(""))
	assert.Equal(t, bound.ID, reg.GetByGiteaUsername("bot-v1").ID)
	assert.Empty(t, reg.GiteaUsernamesByRole(store.RoleAnalyze))
	assert.Equal(t, []string{"bot-v1"}, reg.GiteaUsernamesByRole(store.RoleReview))

	// 更新 gitea_username（传入新结构体）应清除旧键并写入新键
	renamed := *bound
	renamed.GiteaUsername = "bot-v2"
	reg.Refresh(&renamed)
	assert.Nil(t, reg.GetByGiteaUsername("bot-v1"))
	require.NotNil(t, reg.GetByGiteaUsername("bot-v2"))
	assert.Equal(t, bound.ID, reg.GetByGiteaUsername("bot-v2").ID)

	// 原地修改同一指针的 gitea_username 再 Refresh 也必须清掉旧键
	renamed.GiteaUsername = "bot-v3"
	reg.Refresh(&renamed)
	assert.Nil(t, reg.GetByGiteaUsername("bot-v2"))
	require.NotNil(t, reg.GetByGiteaUsername("bot-v3"))

	// 解绑 gitea_username（变为空串）应清掉旧键但保留 ID 索引
	renamed.GiteaUsername = ""
	reg.Refresh(&renamed)
	assert.Nil(t, reg.GetByGiteaUsername("bot-v3"))
	assert.Nil(t, reg.GetByGiteaUsername(""))
	assert.NotNil(t, reg.GetByID(bound.ID))

	// 补绑纯工作台 Agent 后再 Remove，确保不误删其他 Agent
	wb1Updated := *wb1
	wb1Updated.GiteaUsername = "wb1-bot"
	reg.Refresh(&wb1Updated)
	require.NotNil(t, reg.GetByGiteaUsername("wb1-bot"))

	reg.Remove(wb2.ID)
	assert.Nil(t, reg.GetByID(wb2.ID))
	assert.NotNil(t, reg.GetByGiteaUsername("wb1-bot"))

	reg.Remove(wb1.ID)
	assert.Nil(t, reg.GetByID(wb1.ID))
	assert.Nil(t, reg.GetByGiteaUsername("wb1-bot"))
}
