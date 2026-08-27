# memnet (Memory Network)

`memnet` 是一个面向 Coding Agent / 研发工作流的会话与外链知识图谱工具（CLI & SDK）。

通过采集历史会话记录（如 Trae / Claude Code / Codex 等）以及 Agent 运行时的增量 Hook，抽取出核心的外链与上下文关系，构建出以会话为轨迹、以外链为拓扑的高密度知识网络。

---

## 核心设计理念

### 1. 极简二元实体模型 (No Unnecessary Entities)
如无必要，勿增实体。系统收敛为 **2 个核心实体** 与 **2 类关系拓扑边**：

- **核心实体**：
  1. `Session`（会话任务）：记录对话任务 ID、标题、来源渠道及起止时间。
  2. `Link`（唯一外链）：规范化后的 URL、所属域名及类别。
- **关系拓扑边**：
  1. `Session <-> Link`：会话与外链的关联边，承载交互细节属性：`turn_index`（发生轮次）、`direction`（引用方向：`inbound`/`outbound`）、`turn_prompt`（当时用户输入）及 `context`（上下文片段）。
  2. `Link <-> Link`：外链与外链之间的直连拓扑：
     - **同轮共现 (`co_occurred`)**：单轮推导中同时引用的多个链接自动建边并累加权重。
     - **显式衍生/引用 (`references` / `produces` / `embeds`)**：支持从设计文档衍生代码仓库、PRD 关联用例等明确关系。

### 2. 正交的 CRUD 接口设计
CLI 命令严格按原子与正交原则设计：
- `add`：**[增]** 增量写入单轮外链、显式建立链接间拓扑，或从本地 Agent 日志批量同步。
- `get`：**[查]** 检索会话外链全景、反查外链出处与相连外链、全文检索。
- `set`：**[改]** 更新指定会话或外链的元信息。
- `del`：**[删]** 原子删除指定会话或外链（级联清理关联边）。

---

## 快速安装与编译

```bash
# 依赖 Go 1.22+，开启 SQLite FTS 支持
go build --tags "fts5" -o memnet main.go
```

---

## 命令行用法示例

### 1. 批量同步与增量写入 (add)

```bash
# 从本地 Trae 历史会话全量同步
./memnet add --type=sync --limit=-1

# Agent Hook 增量上报单轮对话
./memnet add --type=turn \
  --session-id="sess-123456" \
  --title="实现设备借还 CLI 命令" \
  --turn=1 \
  --prompt="请参考设计文档编写代码" \
  --links-json='[{"url":"https://bytedance.larkoffice.com/docx/xxx","direction":"inbound","context":"用户输入的技术方案"}]'

# 显式建立 Link 到 Link 的关联 (如方案产生代码库)
./memnet add --type=link_relation \
  --from-url="https://bytedance.larkoffice.com/docx/xxx" \
  --to-url="https://code.byted.org/repo/demo" \
  --relation="produces" \
  --desc="基于设计方案创建的 SDK 仓库"
```

### 2. 全文检索与拓扑反查 (get)

```bash
# 全文检索 (支持输出给 Agent 机器消费的 --json)
./memnet get --type=search --json "跨端测试"

# 外链反查 (查哪些会话使用过该外链，以及与它直连的其他 Links)
./memnet get --type=link --json "https://bytedance.larkoffice.com/docx/xxx"

# 会话全景 (查指定 Session 直连的所有外链及对应轮次)
./memnet get --type=session --json "sess-123456"
```

### 3. 修改与删除 (set / del)

```bash
# 更新会话标题
./memnet set --type=session --session-id="sess-123456" --title="新标题"

# 更新外链分类
./memnet set --type=link --url="https://..." --category="code"

# 删除指定会话或链接
./memnet del --type=session --session-id="sess-123456"
./memnet del --type=link --url="https://..."
```

---

## License

MIT
