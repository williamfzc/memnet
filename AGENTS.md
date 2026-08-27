# Session Graph & Knowledge Network Tool (memnet)

`memnet` 是一个基于极简二元实体模型（`Session` 与 `Link`）构建的会话拓扑与外链知识图谱工具。

## 模型架构
- **核心实体**：
  1. `Session`：会话任务（属性：ID, 标题, 来源, 更新时间）
  2. `Link`：外链 URL（属性：URL, 域名, 分类）
- **拓扑边**：
  1. `Session <-> Link`：会话与外链交互边，属性：`turn_index`, `direction` (inbound/outbound), `turn_prompt`, `context`。
  2. `Link <-> Link`：外链直连拓扑，包含同轮共现（`co_occurred`）与显式引用/衍生（`references`, `produces`, `embeds` 等），带 `weight` 权重。

## Agent 常用操作速查

```bash
# 1. 帮助说明
./memnet --help
./memnet get --help

# 2. 全文检索 (输出结构化 JSON)
./memnet get --type=search --json "<关键词>"

# 3. 链接反查 (查关联会话与相连 Links 拓扑)
./memnet get --type=link --json "<外链URL>"

# 4. 会话全景 (查会话的所有外链与发生轮次)
./memnet get --type=session --json "<session_id>"

# 5. 增量写入单轮
./memnet add --type=turn --session-id="..." --turn=1 --prompt="..." --links-json='[{"url":"...","direction":"inbound","context":"..."}]'

# 6. 显式建立外链间关系
./memnet add --type=link_relation --from-url="<doc_url>" --to-url="<repo_url>" --relation="produces"
```
