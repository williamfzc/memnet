package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Session 实体
type Session struct {
	SessionID  string    `json:"session_id"`
	Title      string    `json:"title"`
	Source     string    `json:"source"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	LinksCount int       `json:"links_count,omitempty"`
}

// Link 实体
type LinkItem struct {
	URL       string    `json:"url"`
	Domain    string    `json:"domain"`
	Category  string    `json:"category"`
	Title     string    `json:"title,omitempty"`
	RefCount  int       `json:"ref_count,omitempty"`
	CreatedAt time.Time `json:"first_seen_at"`
}

// Session 与 Link 之间的关联边（附带轮次属性）
type SessionLinkEdge struct {
	SessionID      string `json:"session_id,omitempty"`
	URL            string `json:"url"`
	Domain         string `json:"domain,omitempty"`
	Category       string `json:"category,omitempty"`
	TurnIndex      int    `json:"turn_index"`
	TurnPrompt     string `json:"turn_prompt,omitempty"`
	Direction      string `json:"direction"`
	ContextSnippet string `json:"context,omitempty"`
}

// Link 与 Link 之间的直连拓扑边
type LinkToLinkEdge struct {
	FromURL     string `json:"from_url,omitempty"`
	ToURL       string `json:"to_url"`
	ToDomain    string `json:"to_domain,omitempty"`
	ToCategory  string `json:"to_category,omitempty"`
	Relation    string `json:"relation"` // co_occurred (同轮共现) | references (引用衍生)
	Weight      int    `json:"weight"`
	Description string `json:"description,omitempty"`
}

type SearchResult struct {
	TargetID string  `json:"target_id"`
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Snippet  string  `json:"snippet"`
	Score    float64 `json:"score"`
}

type LinkUsage struct {
	SessionID    string `json:"session_id"`
	SessionTitle string `json:"session_title"`
	TurnIndex    int    `json:"turn_index"`
	TurnPrompt   string `json:"turn_prompt"`
	Direction    string `json:"direction"`
	Context      string `json:"context"`
}

type LinkUsagesResponse struct {
	URL             string           `json:"url"`
	TotalReferences int              `json:"total_references"`
	References      []LinkUsage      `json:"references"`
	RelatedLinks    []LinkToLinkEdge `json:"related_links,omitempty"`
}

type Store struct {
	db *sql.DB
}

func Open(dbPath string) (*Store, error) {
	if dbPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dbPath = filepath.Join(home, ".session_link_graph", "graph.db")
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=ON")
	if err != nil {
		return nil, err
	}

	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		db.Close()
		return nil, err
	}

	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) initSchema() error {
	queries := []string{
		// 1. 实体：Session
		`CREATE TABLE IF NOT EXISTS sessions (
			session_id TEXT PRIMARY KEY,
			title TEXT,
			source TEXT DEFAULT 'trae',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
		// 2. 实体：Link
		`CREATE TABLE IF NOT EXISTS links (
			url TEXT PRIMARY KEY,
			domain TEXT,
			category TEXT,
			title TEXT,
			first_seen_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
		// 3. 关系边 1：Session <-> Link (含 turn_index, prompt, direction, context)
		`CREATE TABLE IF NOT EXISTS session_links (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			url TEXT NOT NULL,
			turn_index INTEGER DEFAULT 1,
			turn_prompt TEXT,
			direction TEXT DEFAULT 'inbound',
			context_snippet TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(session_id, url, turn_index),
			FOREIGN KEY (session_id) REFERENCES sessions(session_id) ON DELETE CASCADE,
			FOREIGN KEY (url) REFERENCES links(url) ON DELETE CASCADE
		);`,
		// 4. 关系边 2：Link <-> Link (直连引用、共现、衍生关联)
		`CREATE TABLE IF NOT EXISTS link_links (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			from_url TEXT NOT NULL,
			to_url TEXT NOT NULL,
			relation TEXT DEFAULT 'co_occurred',
			weight INTEGER DEFAULT 1,
			description TEXT,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(from_url, to_url, relation),
			FOREIGN KEY (from_url) REFERENCES links(url) ON DELETE CASCADE,
			FOREIGN KEY (to_url) REFERENCES links(url) ON DELETE CASCADE
		);`,
		// 5. 检索索引
		`CREATE TABLE IF NOT EXISTS search_index (
			target_id TEXT PRIMARY KEY,
			target_type TEXT,
			title TEXT,
			content TEXT
		);`,
	}

	for _, q := range queries {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("schema init failed on [%s]: %w", q, err)
		}
	}
	return nil
}

func CategorizeURL(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return "web"
	}
	dom := strings.ToLower(parsed.Host)
	if strings.Contains(dom, "feishu") || strings.Contains(dom, "lark") {
		return "doc"
	}
	if strings.Contains(dom, "byted.org") || strings.Contains(dom, "github.com") || strings.Contains(dom, "gitlab") {
		return "code"
	}
	if strings.Contains(dom, "arxiv.org") || strings.Contains(dom, "docs.") || strings.Contains(dom, "developer.") {
		return "ref"
	}
	return "web"
}

// 增 / Ingest: 直接连接 Session 与 Links，并自动推导同轮次内 Link 与 Link 的关联
func (s *Store) IngestTurn(sessionID, title string, turnIndex int, userPrompt string, links []SessionLinkEdge, source string) error {
	if source == "" {
		source = "hook"
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Upsert session
	_, err = tx.Exec(`
		INSERT INTO sessions (session_id, title, source, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(session_id) DO UPDATE SET
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE sessions.title END,
			updated_at = CURRENT_TIMESTAMP;
	`, sessionID, title, source)
	if err != nil {
		return err
	}

	// 2. 更新 Session 搜索索引
	tx.Exec(`
		INSERT INTO search_index (target_id, target_type, title, content)
		VALUES (?, 'session', ?, ?)
		ON CONFLICT(target_id) DO UPDATE SET
			title = excluded.title,
			content = excluded.content;
	`, sessionID, title, userPrompt)

	// 3. Upsert Links & 建立 Session <-> Link 关系边
	var validURLs []string
	for _, l := range links {
		if l.URL == "" {
			continue
		}
		direction := l.Direction
		if direction == "" {
			direction = "inbound"
		}
		cat := CategorizeURL(l.URL)
		parsed, _ := url.Parse(l.URL)
		dom := ""
		if parsed != nil {
			dom = parsed.Host
		}

		_, err = tx.Exec(`
			INSERT INTO links (url, domain, category)
			VALUES (?, ?, ?)
			ON CONFLICT(url) DO NOTHING;
		`, l.URL, dom, cat)
		if err != nil {
			return err
		}

		promptSnippet := userPrompt
		if len(promptSnippet) > 100 {
			promptSnippet = promptSnippet[:100]
		}

		_, err = tx.Exec(`
			INSERT INTO session_links (session_id, url, turn_index, turn_prompt, direction, context_snippet)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(session_id, url, turn_index) DO UPDATE SET
				turn_prompt = excluded.turn_prompt,
				direction = excluded.direction,
				context_snippet = excluded.context_snippet;
		`, sessionID, l.URL, turnIndex, promptSnippet, direction, l.ContextSnippet)
		if err != nil {
			return err
		}

		edgeTargetID := fmt.Sprintf("%s_%d_%s", sessionID, turnIndex, l.URL)
		tx.Exec(`
			INSERT INTO search_index (target_id, target_type, title, content)
			VALUES (?, 'link', ?, ?)
			ON CONFLICT(target_id) DO UPDATE SET
				title = excluded.title,
				content = excluded.content;
		`, edgeTargetID, l.URL, fmt.Sprintf("%s %s %s", l.ContextSnippet, userPrompt, title))

		validURLs = append(validURLs, l.URL)
	}

	// 4. 建立同轮次内 Link <-> Link 的共现与衍生关系边
	for i := 0; i < len(validURLs); i++ {
		for j := i + 1; j < len(validURLs); j++ {
			u1 := validURLs[i]
			u2 := validURLs[j]
			if u1 == u2 {
				continue
			}
			// u1 -> u2
			tx.Exec(`
				INSERT INTO link_links (from_url, to_url, relation, weight, description, updated_at)
				VALUES (?, ?, 'co_occurred', 1, ?, CURRENT_TIMESTAMP)
				ON CONFLICT(from_url, to_url, relation) DO UPDATE SET
					weight = link_links.weight + 1,
					updated_at = CURRENT_TIMESTAMP;
			`, u1, u2, title)

			// u2 -> u1
			tx.Exec(`
				INSERT INTO link_links (from_url, to_url, relation, weight, description, updated_at)
				VALUES (?, ?, 'co_occurred', 1, ?, CURRENT_TIMESTAMP)
				ON CONFLICT(from_url, to_url, relation) DO UPDATE SET
					weight = link_links.weight + 1,
					updated_at = CURRENT_TIMESTAMP;
			`, u2, u1, title)
		}
	}

	return tx.Commit()
}

// 增 / LinkRelation: 手动显式建立 Link 到 Link 的衍生/引用关系
func (s *Store) IngestLinkRelation(fromURL, toURL, relation, description string) error {
	if relation == "" {
		relation = "references"
	}
	_, err := s.db.Exec(`
		INSERT INTO link_links (from_url, to_url, relation, weight, description, updated_at)
		VALUES (?, ?, ?, 1, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(from_url, to_url, relation) DO UPDATE SET
			weight = link_links.weight + 1,
			description = CASE WHEN excluded.description != '' THEN excluded.description ELSE link_links.description END,
			updated_at = CURRENT_TIMESTAMP;
	`, fromURL, toURL, relation, description)
	return err
}

// 查 / Search
func (s *Store) Search(query string, limit int) ([]SearchResult, error) {
	if limit <= 0 {
		limit = 10
	}
	likeQuery := "%" + query + "%"
	rows, err := s.db.Query(`
		SELECT target_id, target_type, title, content
		FROM search_index
		WHERE title LIKE ? OR content LIKE ? OR target_id LIKE ?
		LIMIT ?;
	`, likeQuery, likeQuery, likeQuery, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []SearchResult
	for rows.Next() {
		var item SearchResult
		if err := rows.Scan(&item.TargetID, &item.Type, &item.Title, &item.Snippet); err != nil {
			return nil, err
		}
		if len(item.Snippet) > 120 {
			item.Snippet = item.Snippet[:120] + "..."
		}
		item.Score = 1.0
		results = append(results, item)
	}
	return results, nil
}

// 查 / GetSession: 查询一个 Session 及其直连的所有 Link 边
func (s *Store) GetSession(sessionID string) (*Session, []SessionLinkEdge, error) {
	row := s.db.QueryRow(`
		SELECT session_id, title, source, created_at, updated_at
		FROM sessions
		WHERE session_id = ?;
	`, sessionID)

	var sess Session
	if err := row.Scan(&sess.SessionID, &sess.Title, &sess.Source, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
		return nil, nil, err
	}

	rows, err := s.db.Query(`
		SELECT sl.url, l.domain, l.category, sl.turn_index, sl.turn_prompt, sl.direction, sl.context_snippet
		FROM session_links sl
		JOIN links l ON sl.url = l.url
		WHERE sl.session_id = ?
		ORDER BY sl.turn_index ASC;
	`, sessionID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var edges []SessionLinkEdge
	for rows.Next() {
		var e SessionLinkEdge
		e.SessionID = sessionID
		rows.Scan(&e.URL, &e.Domain, &e.Category, &e.TurnIndex, &e.TurnPrompt, &e.Direction, &e.ContextSnippet)
		edges = append(edges, e)
	}

	sess.LinksCount = len(edges)
	return &sess, edges, nil
}

// 查 / GetLinkUsages: 查询一个 Link 被哪些 Session 直连引用，以及与其相连的其他 Link
func (s *Store) GetLinkUsages(targetURL string) (*LinkUsagesResponse, error) {
	// 1. 查引用此 Link 的 Sessions
	rows, err := s.db.Query(`
		SELECT s.session_id, s.title, sl.turn_index, sl.turn_prompt, sl.direction, sl.context_snippet
		FROM session_links sl
		JOIN sessions s ON sl.session_id = s.session_id
		WHERE sl.url = ?
		ORDER BY s.updated_at DESC;
	`, targetURL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var usages []LinkUsage
	for rows.Next() {
		var u LinkUsage
		if err := rows.Scan(&u.SessionID, &u.SessionTitle, &u.TurnIndex, &u.TurnPrompt, &u.Direction, &u.Context); err != nil {
			return nil, err
		}
		if len(u.TurnPrompt) > 80 {
			u.TurnPrompt = u.TurnPrompt[:80] + "..."
		}
		usages = append(usages, u)
	}

	// 2. 查与此 Link 直接相连的其他 Links (Link <-> Link)
	rRows, err := s.db.Query(`
		SELECT ll.to_url, l.domain, l.category, ll.relation, ll.weight, ll.description
		FROM link_links ll
		JOIN links l ON ll.to_url = l.url
		WHERE ll.from_url = ?
		ORDER BY ll.weight DESC
		LIMIT 20;
	`, targetURL)
	var related []LinkToLinkEdge
	if err == nil {
		for rRows.Next() {
			var r LinkToLinkEdge
			rRows.Scan(&r.ToURL, &r.ToDomain, &r.ToCategory, &r.Relation, &r.Weight, &r.Description)
			related = append(related, r)
		}
		rRows.Close()
	}

	return &LinkUsagesResponse{
		URL:             targetURL,
		TotalReferences: len(usages),
		References:      usages,
		RelatedLinks:    related,
	}, nil
}

// 改 / Set
func (s *Store) UpdateSessionTitle(sessionID, title string) error {
	_, err := s.db.Exec(`UPDATE sessions SET title = ?, updated_at = CURRENT_TIMESTAMP WHERE session_id = ?;`, title, sessionID)
	return err
}

func (s *Store) UpdateLinkCategory(targetURL, category string) error {
	_, err := s.db.Exec(`UPDATE links SET category = ? WHERE url = ?;`, category, targetURL)
	return err
}

// 删 / Del
func (s *Store) DeleteSession(sessionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM sessions WHERE session_id = ?;`, sessionID); err != nil {
		return err
	}
	tx.Exec(`DELETE FROM search_index WHERE target_id LIKE ?;`, sessionID+"%")
	return tx.Commit()
}

func (s *Store) DeleteLink(targetURL string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM links WHERE url = ?;`, targetURL); err != nil {
		return err
	}
	tx.Exec(`DELETE FROM link_links WHERE from_url = ? OR to_url = ?;`, targetURL, targetURL)
	tx.Exec(`DELETE FROM search_index WHERE title = ? OR target_id LIKE ?;`, targetURL, "%"+targetURL+"%")
	return tx.Commit()
}
