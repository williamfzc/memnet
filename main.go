package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/williamfzc/memnet/store"
	"github.com/williamfzc/memnet/sync"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]

	// 支持 memnet -h / --help / help
	if cmd == "help" || cmd == "--help" || cmd == "-h" {
		printUsage()
		return
	}

	// 检查子命令的 help: memnet add --help 等
	if len(os.Args) >= 3 && (os.Args[2] == "--help" || os.Args[2] == "-h" || os.Args[2] == "help") {
		printSubcommandUsage(cmd)
		return
	}

	dbPath := ""

	switch cmd {
	// ==========================================
	// 1. ADD / 增：增量上报链接、关联边或批量同步
	// ==========================================
	case "add":
		fs := flag.NewFlagSet("add", flag.ContinueOnError)
		fs.Usage = func() { printSubcommandUsage("add") }
		subType := fs.String("type", "turn", "Target entity type: turn | link_relation | sync")
		sessionID := fs.String("session-id", "", "Session ID (for type=turn)")
		title := fs.String("title", "", "Session Title")
		turn := fs.Int("turn", 1, "Turn Index (for type=turn)")
		prompt := fs.String("prompt", "", "Turn prompt (for type=turn)")
		linksJSON := fs.String("links-json", "[]", "Links JSON: [{'url':'...', 'direction':'inbound|outbound', 'context':'...'}]")
		fromURL := fs.String("from-url", "", "Source URL (for type=link_relation)")
		toURL := fs.String("to-url", "", "Target URL (for type=link_relation)")
		relation := fs.String("relation", "references", "Relation: references | derives | embeds (for type=link_relation)")
		description := fs.String("desc", "", "Description context (for type=link_relation)")
		source := fs.String("source", "hook", "Source tag")
		traeDB := fs.String("trae-db", "", "Trae db path (for type=sync)")
		limit := fs.Int("limit", 150, "Limit sessions (for type=sync)")
		fs.StringVar(&dbPath, "db", "", "Database path")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(0)
		}

		s, err := store.Open(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening db: %v\n", err)
			os.Exit(1)
		}
		defer s.Close()

		if *subType == "sync" {
			res, err := sync.SyncFromTrae(s, *traeDB, *limit)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Sync failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":          "ok",
				"operation":       "sync",
				"synced_sessions": res.SyncedSessions,
				"synced_links":    res.SyncedLinks,
			})
			fmt.Println(string(out))
		} else if *subType == "link_relation" {
			if *fromURL == "" || *toURL == "" {
				fmt.Fprintln(os.Stderr, "Error: --from-url and --to-url are required for link_relation")
				os.Exit(1)
			}
			if err := s.IngestLinkRelation(*fromURL, *toURL, *relation, *description); err != nil {
				fmt.Fprintf(os.Stderr, "Add link relation failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":    "ok",
				"operation": "add",
				"type":      "link_relation",
				"from_url":  *fromURL,
				"to_url":    *toURL,
				"relation":  *relation,
			})
			fmt.Println(string(out))
		} else {
			if *sessionID == "" {
				fmt.Fprintln(os.Stderr, "Error: --session-id is required for adding a turn")
				os.Exit(1)
			}
			var links []store.SessionLinkEdge
			json.Unmarshal([]byte(*linksJSON), &links)

			if err := s.IngestTurn(*sessionID, *title, *turn, *prompt, links, *source); err != nil {
				fmt.Fprintf(os.Stderr, "Add turn failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":      "ok",
				"operation":   "add",
				"session_id":  *sessionID,
				"turn":        *turn,
				"links_count": len(links),
			})
			fmt.Println(string(out))
		}

	// ==========================================
	// 2. GET / 查：全景读取、反查与检索
	// ==========================================
	case "get":
		fs := flag.NewFlagSet("get", flag.ContinueOnError)
		fs.Usage = func() { printSubcommandUsage("get") }
		targetType := fs.String("type", "session", "Query type: session | link | search")
		limit := fs.Int("limit", 10, "Limit count (for type=search)")
		asJSON := fs.Bool("json", false, "Output format as JSON")
		fs.StringVar(&dbPath, "db", "", "Database path")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(0)
		}

		s, err := store.Open(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening db: %v\n", err)
			os.Exit(1)
		}
		defer s.Close()

		switch *targetType {
		case "session":
			if fs.NArg() < 1 {
				fmt.Fprintln(os.Stderr, "Error: session_id argument required (e.g., ./memnet get --type=session <session_id>)")
				os.Exit(1)
			}
			sessionID := fs.Arg(0)
			sess, edges, err := s.GetSession(sessionID)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Get session failed: %v\n", err)
				os.Exit(1)
			}
			if *asJSON {
				out, _ := json.MarshalIndent(map[string]interface{}{"session": sess, "links": edges}, "", "  ")
				fmt.Println(string(out))
			} else {
				fmt.Printf("Session: %s (%s)\n", sess.Title, sess.SessionID)
				fmt.Printf("Created: %v | Total %d links\n", sess.CreatedAt.Format("2006-01-02 15:04:05"), len(edges))
				fmt.Println("============================================================")
				for _, e := range edges {
					fmt.Printf("• [Turn %d] [%s] %s\n", e.TurnIndex, e.Direction, e.URL)
					if e.TurnPrompt != "" {
						fmt.Printf("  Prompt: %s\n", e.TurnPrompt)
					}
					if e.ContextSnippet != "" {
						fmt.Printf("  Context: %s\n", e.ContextSnippet)
					}
					fmt.Println("----------------------------------------")
				}
			}

		case "link":
			if fs.NArg() < 1 {
				fmt.Fprintln(os.Stderr, "Error: url argument required (e.g., ./memnet get --type=link <url>)")
				os.Exit(1)
			}
			targetURL := fs.Arg(0)
			usages, err := s.GetLinkUsages(targetURL)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Get link failed: %v\n", err)
				os.Exit(1)
			}
			if *asJSON {
				out, _ := json.MarshalIndent(usages, "", "  ")
				fmt.Println(string(out))
			} else {
				fmt.Printf("Link: %s\n", usages.URL)
				fmt.Printf("Total Session References: %d\n", usages.TotalReferences)
				fmt.Println("============================================================")
				for _, ref := range usages.References {
					fmt.Printf("• Session: %s (ID: %s)\n", ref.SessionTitle, ref.SessionID)
					fmt.Printf("  Turn %d | Prompt: %s\n", ref.TurnIndex, ref.TurnPrompt)
					if ref.Context != "" {
						fmt.Printf("  Context: %s\n", ref.Context)
					}
					fmt.Println("----------------------------------------")
				}
				if len(usages.RelatedLinks) > 0 {
					fmt.Println("Related Links (Direct Link <-> Link topology):")
					for _, rl := range usages.RelatedLinks {
						fmt.Printf("  -> [%s, weight:%d] %s\n", rl.Relation, rl.Weight, rl.ToURL)
					}
					fmt.Println("============================================================")
				}
			}

		case "search":
			if fs.NArg() < 1 {
				fmt.Fprintln(os.Stderr, "Error: search keyword required (e.g., ./memnet get --type=search <keyword>)")
				os.Exit(1)
			}
			query := fs.Arg(0)
			results, err := s.Search(query, *limit)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Search failed: %v\n", err)
				os.Exit(1)
			}
			if *asJSON {
				out, _ := json.MarshalIndent(results, "", "  ")
				fmt.Println(string(out))
			} else {
				fmt.Printf("Search Query: '%s' (Found %d matches)\n", query, len(results))
				fmt.Println("============================================================")
				for _, r := range results {
					fmt.Printf("[%s] %s\n", r.Type, r.Title)
					if r.Snippet != "" {
						fmt.Printf("  Snippet: %s\n", r.Snippet)
					}
					fmt.Printf("  Target ID: %s (Score: %.3f)\n", r.TargetID, r.Score)
					fmt.Println("----------------------------------------")
				}
			}

		default:
			fmt.Fprintf(os.Stderr, "Unknown get type: %s (choose: session | link | search)\n", *targetType)
			os.Exit(1)
		}

	// ==========================================
	// 3. SET / 改：更新会话、实体元信息
	// ==========================================
	case "set":
		fs := flag.NewFlagSet("set", flag.ContinueOnError)
		fs.Usage = func() { printSubcommandUsage("set") }
		targetType := fs.String("type", "session", "Entity type: session | link")
		sessionID := fs.String("session-id", "", "Session ID (for type=session)")
		title := fs.String("title", "", "Updated Title")
		targetURL := fs.String("url", "", "URL (for type=link)")
		category := fs.String("category", "", "Updated Category (for type=link)")
		fs.StringVar(&dbPath, "db", "", "Database path")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(0)
		}

		s, err := store.Open(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening db: %v\n", err)
			os.Exit(1)
		}
		defer s.Close()

		if *targetType == "session" {
			if *sessionID == "" {
				fmt.Fprintln(os.Stderr, "Error: --session-id required for set session")
				os.Exit(1)
			}
			if err := s.UpdateSessionTitle(*sessionID, *title); err != nil {
				fmt.Fprintf(os.Stderr, "Update session failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":     "ok",
				"operation":  "set",
				"type":       "session",
				"session_id": *sessionID,
				"new_title":  *title,
			})
			fmt.Println(string(out))
		} else if *targetType == "link" {
			if *targetURL == "" {
				fmt.Fprintln(os.Stderr, "Error: --url required for set link")
				os.Exit(1)
			}
			if err := s.UpdateLinkCategory(*targetURL, *category); err != nil {
				fmt.Fprintf(os.Stderr, "Update link failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":       "ok",
				"operation":    "set",
				"type":         "link",
				"url":          *targetURL,
				"new_category": *category,
			})
			fmt.Println(string(out))
		}

	// ==========================================
	// 4. DEL / 删：原子删除会话或链接
	// ==========================================
	case "del":
		fs := flag.NewFlagSet("del", flag.ContinueOnError)
		fs.Usage = func() { printSubcommandUsage("del") }
		targetType := fs.String("type", "session", "Entity type: session | link")
		sessionID := fs.String("session-id", "", "Session ID (for type=session)")
		targetURL := fs.String("url", "", "URL (for type=link)")
		fs.StringVar(&dbPath, "db", "", "Database path")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(0)
		}

		s, err := store.Open(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening db: %v\n", err)
			os.Exit(1)
		}
		defer s.Close()

		if *targetType == "session" {
			if *sessionID == "" {
				fmt.Fprintln(os.Stderr, "Error: --session-id required for del session")
				os.Exit(1)
			}
			if err := s.DeleteSession(*sessionID); err != nil {
				fmt.Fprintf(os.Stderr, "Delete session failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":     "ok",
				"operation":  "del",
				"type":       "session",
				"session_id": *sessionID,
			})
			fmt.Println(string(out))
		} else if *targetType == "link" {
			if *targetURL == "" {
				fmt.Fprintln(os.Stderr, "Error: --url required for del link")
				os.Exit(1)
			}
			if err := s.DeleteLink(*targetURL); err != nil {
				fmt.Fprintf(os.Stderr, "Delete link failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.Marshal(map[string]interface{}{
				"status":    "ok",
				"operation": "del",
				"type":      "link",
				"url":       *targetURL,
			})
			fmt.Println(string(out))
		}

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`memnet — 极简两实体拓扑图谱工具 (Session <-> Link 及 Link <-> Link)

使用说明:
  memnet <command> [options] [arguments]
  memnet <command> --help  (查看子命令详细帮助)

正交 CRUD 核心命令:
  add    [增] 添加会话与外链关联、显式建立链接间关系，或从 Trae 历史日志全量同步
  get    [查] 检索会话外链、反查外链出处与相连外链、全文检索 (支持 --json)
  set    [改] 更新指定会话或外链的元信息与分类
  del    [删] 原子删除指定会话或外链

快速示例:
  # 1. 全文检索
  memnet get --type=search --json "跨三端测试"

  # 2. 反查某个文档/外链的引用会话及直接相连的其他外链 (Link <-> Link)
  memnet get --type=link --json "https://bytedance.larkoffice.com/docx/QUKIdFc9PoPL3Rx0w3ycvp2fngd"

  # 3. 查某会话的所有关联外链与当时轮次
  memnet get --type=session --json "01a03d1d-a482-7270-936d-f1e993743d9f"

  # 4. 显式建立 Link 到 Link 的衍生/引用关系
  memnet add --type=link_relation --from-url="https://...doc" --to-url="https://...repo" --relation="produces"`)
}

func printSubcommandUsage(cmd string) {
	switch cmd {
	case "add":
		fmt.Println(`用法: memnet add --type=<turn|link_relation|sync> [options]

描述:
  [增] 建立 Session 与 Link，或 Link 与 Link 之间的关系。

参数说明:
  --type string
        操作类型:
        - turn: 写入会话单轮对话与外链 (默认)
        - link_relation: 显式建立 Link 到 Link 的关联 (如 references, produces, embeds)
        - sync: 从 Trae 历史日志中批量同步
  --from-url string
        源外链 URL (type=link_relation 时必填)
  --to-url string
        目标外链 URL (type=link_relation 时必填)
  --relation string
        关系类型 (如 references, produces, embeds, 默认 references)
  --desc string
        关联描述/背景 (type=link_relation 时可选)
  --session-id string
        会话唯一 ID (type=turn 时必填)
  --turn int
        该关系发生的轮次序号 (从 1 开始, 默认 1)
  --prompt string
        该轮次的用户输入/意图
  --links-json string
        链接数组 JSON: [{"url":"https://...","direction":"inbound|outbound","context":"说明"}]
  --limit int
        同步会话数量限制 (type=sync 时生效, -1 表示全量同步)
  --db string
        图数据库存储路径 (默认 ~/.session_link_graph/graph.db)`)

	case "get":
		fmt.Println(`用法: memnet get --type=<session|link|search> [options] <argument>

描述:
  [查] 检索图谱数据。支持机器消费的 --json 格式。

参数说明:
  --type string
        查询类型:
        - search:  全文检索会话与链接 (参数: 关键词)
        - link:    反查链接被引用的会话列表及相连的 Link 拓扑 (参数: 完整 URL)
        - session: 查询会话直连的所有外链 (参数: session_id)
  --json
        以结构化 JSON 格式输出 (推荐 Agent 消费时开启)
  --limit int
        返回结果最大数量 (type=search 时生效, 默认 10)
  --db string
        图数据库存储路径 (默认 ~/.session_link_graph/graph.db)`)

	case "set":
		fmt.Println(`用法: memnet set --type=<session|link> [options]

描述:
  [改] 用于更新会话或外链的元属性。

参数说明:
  --type string
        实体类型: session | link
  --session-id string
        待修改的会话 ID (type=session 时必填)
  --title string
        更新后的会话标题
  --url string
        待修改的外链 URL (type=link 时必填)
  --category string
        更新后的分类
  --db string
        图数据库存储路径 (默认 ~/.session_link_graph/graph.db)`)

	case "del":
		fmt.Println(`用法: memnet del --type=<session|link> [options]

描述:
  [删] 原子删除指定会话（及关联边）或指定外链（级联删除 Link 边）。

参数说明:
  --type string
        实体类型: session | link
  --session-id string
        待删除的会话 ID (type=session 时必填)
  --url string
        待删除的外链 URL (type=link 时必填)
  --db string
        图数据库存储路径 (默认 ~/.session_link_graph/graph.db)`)
	}
}
