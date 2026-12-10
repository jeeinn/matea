package store

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cjkBigrams 将文本中的连续 CJK 字符拆为二元组并保留英文/数字词元，
// 用于在 SQLite FTS5 unicode61 分词器下零依赖支持 2 字及以上中文子串检索。
func cjkBigrams(input string) string {
	var parts []string
	var asciiBuf strings.Builder
	var cjkRun []rune

	flushASCII := func() {
		if asciiBuf.Len() > 0 {
			parts = append(parts, strings.ToLower(asciiBuf.String()))
			asciiBuf.Reset()
		}
	}
	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		if len(cjkRun) == 1 {
			parts = append(parts, string(cjkRun[0]))
		} else {
			for i := 0; i < len(cjkRun)-1; i++ {
				parts = append(parts, string(cjkRun[i:i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range input {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			flushCJK()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return strings.Join(parts, " ")
}

// TestSQLiteFTS5AndChineseRetrievalSmoke 验证当前 modernc.org/sqlite（纯 Go，无 CGO）
// 原生支持 FTS5 外部内容表、同步触发器、bm25() 排序，以及基于二元组的中文+英文混合检索。
// 为 P0 落地 project_memories_fts 提供实证基线（T0.3）。
func TestSQLiteFTS5AndChineseRetrievalSmoke(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "fts5_smoke.db")
	db, err := Open(dbPath)
	require.NoError(t, err)
	defer db.Close()

	// 验证 FTS5 外部内容表 + 同步触发器可用
	stmts := []string{
		`CREATE TABLE smoke_memories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			page_key TEXT NOT NULL,
			tier TEXT NOT NULL,
			title TEXT NOT NULL,
			content_md TEXT NOT NULL,
			search_tokens TEXT NOT NULL
		)`,
		`CREATE VIRTUAL TABLE smoke_memories_fts USING fts5(
			title, content_md, search_tokens,
			content='smoke_memories', content_rowid='id',
			tokenize='unicode61'
		)`,
		`CREATE TRIGGER smoke_memories_ai AFTER INSERT ON smoke_memories BEGIN
			INSERT INTO smoke_memories_fts(rowid, title, content_md, search_tokens)
			VALUES (new.id, new.title, new.content_md, new.search_tokens);
		END`,
		`CREATE TRIGGER smoke_memories_ad AFTER DELETE ON smoke_memories BEGIN
			INSERT INTO smoke_memories_fts(smoke_memories_fts, rowid, title, content_md, search_tokens)
			VALUES ('delete', old.id, old.title, old.content_md, old.search_tokens);
		END`,
		`CREATE TRIGGER smoke_memories_au AFTER UPDATE ON smoke_memories BEGIN
			INSERT INTO smoke_memories_fts(smoke_memories_fts, rowid, title, content_md, search_tokens)
			VALUES ('delete', old.id, old.title, old.content_md, old.search_tokens);
			INSERT INTO smoke_memories_fts(rowid, title, content_md, search_tokens)
			VALUES (new.id, new.title, new.content_md, new.search_tokens);
		END`,
	}
	for _, s := range stmts {
		_, err := db.Exec(s)
		require.NoError(t, err, "SQL failed: %s", s)
	}

	insertDoc := func(pageKey, tier, title, content string) int64 {
		tokens := cjkBigrams(title + " " + content)
		res, err := db.Exec(
			`INSERT INTO smoke_memories (page_key, tier, title, content_md, search_tokens) VALUES (?, ?, ?, ?, ?)`,
			pageKey, tier, title, content, tokens,
		)
		require.NoError(t, err)
		id, err := res.LastInsertId()
		require.NoError(t, err)
		return id
	}

	idAuth := insertDoc("arch/auth-jwt", "core", "前后端鉴权契约", "后端签发 JWT refresh token，前端通过 Authorization Bearer 传递")
	_ = insertDoc("proc/e2e-test", "procedural", "联调测试流程", "执行 go test ./... 并启动本地 mock Gitea 验证回归用例")

	search := func(query string) []string {
		ftsQuery := cjkBigrams(query)
		rows, err := db.Query(`
			SELECT m.page_key
			FROM smoke_memories_fts f
			JOIN smoke_memories m ON m.id = f.rowid
			WHERE smoke_memories_fts MATCH ?
			ORDER BY bm25(smoke_memories_fts)
		`, ftsQuery)
		require.NoError(t, err)
		defer rows.Close()

		var keys []string
		for rows.Next() {
			var k string
			require.NoError(t, rows.Scan(&k))
			keys = append(keys, k)
		}
		require.NoError(t, rows.Err())
		return keys
	}

	// 1. 纯中文 2 字/多字检索
	assert.Equal(t, []string{"arch/auth-jwt"}, search("鉴权"))
	assert.Equal(t, []string{"proc/e2e-test"}, search("测试流程"))

	// 2. 中英混合检索
	assert.Equal(t, []string{"arch/auth-jwt"}, search("前端 JWT"))

	// 3. 更新同步触发器验证（需求变更后旧词不再命中、新词命中）
	newTitle := "前后端单点登录契约"
	newContent := "已迁移至 OIDC 单点登录，废弃旧 Cookie 会话"
	_, err = db.Exec(
		`UPDATE smoke_memories SET title=?, content_md=?, search_tokens=? WHERE id=?`,
		newTitle, newContent, cjkBigrams(newTitle+" "+newContent), idAuth,
	)
	require.NoError(t, err)
	assert.Empty(t, search("JWT"))
	assert.Equal(t, []string{"arch/auth-jwt"}, search("单点登录 OIDC"))

	// 4. 删除同步触发器验证
	_, err = db.Exec(`DELETE FROM smoke_memories WHERE id=?`, idAuth)
	require.NoError(t, err)
	assert.Empty(t, search("OIDC"))
}
