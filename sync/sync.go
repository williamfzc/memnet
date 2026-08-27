package sync

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/williamfzc/memnet/store"
	_ "github.com/mattn/go-sqlite3"
)

var urlRegex = regexp.MustCompile(`https?://[a-zA-Z0-9_\-\./\?\=\&\#\:\%\@\+\~]+`)
var ignoreDomains = map[string]bool{
	"example.com":     true,
	"example.invalid": true,
	"schema.org":      true,
	"w3.org":          true,
}

func cleanURL(u string) string {
	trimCutset := ".,;()[]{}<>\x22\x27"
	u = strings.Trim(u, trimCutset)
	parsed, err := url.Parse(u)
	if err != nil || len(u) < 12 {
		return ""
	}
	if ignoreDomains[strings.ToLower(parsed.Host)] {
		return ""
	}
	return u
}

type SyncResult struct {
	SyncedSessions int `json:"synced_sessions"`
	SyncedLinks    int `json:"synced_links"`
}

type TraeEvent struct {
	Type    string                 `json:"type"`
	Payload map[string]interface{} `json:"payload"`
}

func SyncFromTrae(s *store.Store, traeDBPath string, limit int) (*SyncResult, error) {
	if traeDBPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		traeDBPath = filepath.Join(home, ".trae", "cli", "state_5.sqlite")
	}

	if _, err := os.Stat(traeDBPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("trae db not found at %s", traeDBPath)
	}

	traeDB, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?mode=ro", traeDBPath))
	if err != nil {
		return nil, err
	}
	defer traeDB.Close()

	query := `
		SELECT id, rollout_path, title, first_user_message
		FROM threads
		WHERE rollout_path IS NOT NULL
		ORDER BY created_at DESC
	`
	var rows *sql.Rows
	if limit > 0 {
		query += " LIMIT ?;"
		rows, err = traeDB.Query(query, limit)
	} else {
		query += ";"
		rows, err = traeDB.Query(query)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := &SyncResult{}

	for rows.Next() {
		var tid, rpath, title, firstMsg sql.NullString
		if err := rows.Scan(&tid, &rpath, &title, &firstMsg); err != nil {
			continue
		}

		if !rpath.Valid || rpath.String == "" {
			continue
		}

		fInfo, err := os.Stat(rpath.String)
		if err != nil || fInfo.Size() == 0 {
			continue
		}

		sessionTitle := title.String
		if sessionTitle == "" {
			words := strings.Fields(firstMsg.String)
			sessionTitle = strings.Join(words, " ")
			if len(sessionTitle) > 40 {
				sessionTitle = sessionTitle[:40]
			}
			if sessionTitle == "" {
				sessionTitle = fmt.Sprintf("Session_%s", tid.String[:8])
			}
		}

		file, err := os.Open(rpath.String)
		if err != nil {
			continue
		}

		scanner := bufio.NewScanner(file)
		buf := make([]byte, 0, 1024*1024)
		scanner.Buffer(buf, 10*1024*1024)

		turnIdx := 0
		turnUserMsg := ""
		var turnLinks []store.SessionLinkEdge

		commitCurrentTurn := func() {
			if turnIdx > 0 && (len(turnLinks) > 0 || turnUserMsg != "") {
				if err := s.IngestTurn(tid.String, sessionTitle, turnIdx, turnUserMsg, turnLinks, "trae"); err == nil {
					res.SyncedLinks += len(turnLinks)
				}
			}
		}

		for scanner.Scan() {
			line := scanner.Bytes()
			var ev TraeEvent
			if err := json.Unmarshal(line, &ev); err != nil {
				continue
			}

			if ev.Type == "event_msg" && ev.Payload != nil {
				eType, _ := ev.Payload["type"].(string)
				switch eType {
				case "task_started":
					commitCurrentTurn()
					turnIdx++
					turnUserMsg = ""
					turnLinks = nil
				case "user_message":
					msg, _ := ev.Payload["message"].(string)
					turnUserMsg = msg
					for _, rawU := range urlRegex.FindAllString(msg, -1) {
						if cu := cleanURL(rawU); cu != "" {
							ctx := msg
							if len(ctx) > 100 {
								ctx = ctx[:100]
							}
							turnLinks = append(turnLinks, store.SessionLinkEdge{
								URL:            cu,
								Direction:      "inbound",
								ContextSnippet: ctx,
							})
						}
					}
				case "agent_message", "item_completed":
					rawBytes, _ := json.Marshal(ev.Payload)
					str := string(rawBytes)
					for _, rawU := range urlRegex.FindAllString(str, -1) {
						if cu := cleanURL(rawU); cu != "" {
							ctx := str
							if len(ctx) > 100 {
								ctx = ctx[:100]
							}
							turnLinks = append(turnLinks, store.SessionLinkEdge{
								URL:            cu,
								Direction:      "outbound",
								ContextSnippet: ctx,
							})
						}
					}
				}
			}
		}
		commitCurrentTurn()
		file.Close()
		res.SyncedSessions++
	}

	return res, nil
}
