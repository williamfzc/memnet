package web

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/williamfzc/memnet/store"
)

const htmlTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Agent 会话与链接图谱导航器</title>
    <script src="https://cdn.jsdelivr.net/npm/echarts@5.4.3/dist/echarts.min.js"></script>
    <style>
        * { margin: 0; padding: 0; box-sizing: border-box; }
        body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #0f172a; color: #f8fafc; height: 100vh; overflow: hidden; display: flex; flex-direction: column; }
        
        header {
            height: 50px; background: #1e293b; border-bottom: 1px solid #334155;
            display: flex; align-items: center; justify-content: space-between; padding: 0 16px;
        }
        .brand { font-size: 15px; font-weight: 600; color: #38bdf8; display: flex; align-items: center; gap: 8px; }
        .search-box {
            display: flex; align-items: center; background: #0f172a; border: 1px solid #475569; border-radius: 6px; padding: 4px 10px; width: 340px;
        }
        .search-box input {
            background: transparent; border: none; outline: none; color: #f8fafc; font-size: 13px; width: 100%;
        }
        .stats-badge { font-size: 12px; color: #94a3b8; }

        .main-layout { flex: 1; display: flex; height: calc(100vh - 50px); }
        
        /* 左侧列表 */
        .sidebar { width: 340px; background: #1e293b; border-right: 1px solid #334155; display: flex; flex-direction: column; }
        .tabs { display: flex; border-bottom: 1px solid #334155; background: #0f172a; }
        .tab-btn {
            flex: 1; padding: 10px; text-align: center; font-size: 13px; font-weight: 500; cursor: pointer; color: #94a3b8; border: none; background: transparent;
        }
        .tab-btn.active { color: #38bdf8; border-bottom: 2px solid #38bdf8; background: #1e293b; font-weight: 600; }
        .list-container { flex: 1; overflow-y: auto; padding: 8px; }
        
        .item-card {
            padding: 9px 12px; border-radius: 6px; margin-bottom: 6px; background: #0f172a; border: 1px solid #334155; cursor: pointer; transition: all 0.15s ease;
        }
        .item-card:hover { border-color: #38bdf8; background: #1e293b; }
        .item-card.active { border-color: #38bdf8; background: #1e3a5f; }
        .item-title { font-size: 13px; font-weight: 500; color: #f8fafc; margin-bottom: 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
        .item-meta { font-size: 11px; color: #94a3b8; display: flex; justify-content: space-between; }
        .tag { padding: 1px 5px; border-radius: 3px; font-size: 10px; background: #334155; color: #cbd5e1; }

        /* 右侧主区域 */
        .content-area { flex: 1; display: flex; flex-direction: column; background: #0b0f19; position: relative; }
        #graph-view { flex: 1; width: 100%; height: 100%; min-height: 200px; }
        
        /* 底部时间线与溯源 */
        .timeline-panel {
            height: 220px; background: #1e293b; border-top: 1px solid #334155; padding: 12px 16px; overflow-y: auto;
        }
        .timeline-header { font-size: 13px; font-weight: 600; color: #38bdf8; margin-bottom: 10px; display: flex; justify-content: space-between; }
        .turn-item { display: flex; margin-bottom: 8px; font-size: 12px; }
        .turn-badge { width: 55px; color: #38bdf8; font-weight: 600; flex-shrink: 0; }
        .turn-content { flex: 1; color: #cbd5e1; }
        .turn-links { margin-top: 4px; display: flex; flex-wrap: wrap; gap: 6px; }
        .link-pill {
            font-size: 11px; background: #0f172a; border: 1px solid #3b82f6; color: #60a5fa; padding: 2px 6px; border-radius: 4px; text-decoration: none; display: inline-flex; align-items: center; gap: 4px;
        }
        .link-pill:hover { background: #1d4ed8; color: #fff; }
    </style>
</head>
<body>
    <header>
        <div class="brand">
            <span>⚡</span>
            <span>Agent Session & Link Knowledge Navigator</span>
        </div>
        <div class="search-box">
            <input type="text" id="searchInput" placeholder="搜索会话意图或链接关键词..." oninput="onSearch()">
        </div>
        <div class="stats-badge" id="statsBadge">加载中...</div>
    </header>
    
    <div class="main-layout">
        <div class="sidebar">
            <div class="tabs">
                <button class="tab-btn active" id="tabSess" onclick="switchTab('sessions')">会话 (<span id="sessCount">0</span>)</button>
                <button class="tab-btn" id="tabLink" onclick="switchTab('links')">高频链接 (<span id="linkCount">0</span>)</button>
            </div>
            <div class="list-container" id="listContainer"></div>
        </div>
        
        <div class="content-area">
            <div id="graph-view"></div>
            <div class="timeline-panel" id="timelinePanel">
                <div class="timeline-header">
                    <span id="detailTitle">请在左侧选择一个会话或链接</span>
                    <span id="detailMeta" style="color: #94a3b8; font-size: 11px;"></span>
                </div>
                <div id="timelineBody">
                    <div style="color: #64748b; font-size: 12px; text-align: center; margin-top: 40px;">
                        选择左侧卡片或点击图谱节点，即时查看该任务的多轮推进过程与精确引用出处。
                    </div>
                </div>
            </div>
        </div>
    </div>

    <script>
        var rawData = __RAW_DATA_PLACEHOLDER__;
        var currentTab = 'sessions';
        var selectedSessionId = null;
        var selectedUrl = null;
        var chart = null;

        function init() {
            chart = echarts.init(document.getElementById('graph-view'));
            var sCount = rawData.sessions ? rawData.sessions.length : 0;
            var lCount = rawData.top_links ? rawData.top_links.length : 0;
            document.getElementById('sessCount').innerText = sCount;
            document.getElementById('linkCount').innerText = lCount;
            document.getElementById('statsBadge').innerText = '收录活跃会话 ' + sCount + ' 个 · 重点外链 ' + lCount + ' 条';
            
            renderList(rawData.sessions || []);
            if (rawData.sessions && rawData.sessions.length > 0) {
                selectSession(rawData.sessions[0].id);
            }
        }

        function switchTab(tab) {
            currentTab = tab;
            document.getElementById('tabSess').className = tab === 'sessions' ? 'tab-btn active' : 'tab-btn';
            document.getElementById('tabLink').className = tab === 'links' ? 'tab-btn active' : 'tab-btn';
            onSearch();
        }

        function onSearch() {
            var q = document.getElementById('searchInput').value.toLowerCase().trim();
            if (currentTab === 'sessions') {
                var filtered = (rawData.sessions || []).filter(function(s) {
                    return (s.title && s.title.toLowerCase().indexOf(q) !== -1) || s.id.indexOf(q) !== -1;
                });
                renderList(filtered);
            } else {
                var filtered = (rawData.top_links || []).filter(function(l) {
                    return l.url.toLowerCase().indexOf(q) !== -1 || (l.domain && l.domain.toLowerCase().indexOf(q) !== -1);
                });
                renderList(filtered);
            }
        }

        function renderList(items) {
            var container = document.getElementById('listContainer');
            container.innerHTML = '';
            var renderItems = items.slice(0, 100);
            renderItems.forEach(function(it) {
                var card = document.createElement('div');
                card.className = 'item-card';
                if (currentTab === 'sessions') {
                    if (selectedSessionId === it.id) card.className += ' active';
                    card.innerHTML = '<div class="item-title" title="' + it.title + '">' + it.title + '</div>' +
                        '<div class="item-meta">' +
                            '<span>' + it.turns + ' 轮推导</span>' +
                            '<span class="tag">' + it.links + ' 链接</span>' +
                        '</div>';
                    card.onclick = function() { selectSession(it.id); };
                } else {
                    if (selectedUrl === it.url) card.className += ' active';
                    card.innerHTML = '<div class="item-title" title="' + it.url + '">' + it.url + '</div>' +
                        '<div class="item-meta">' +
                            '<span>' + it.domain + '</span>' +
                            '<span class="tag">' + it.refs + ' 次引用</span>' +
                        '</div>';
                    card.onclick = function() { selectLink(it.url); };
                }
                container.appendChild(card);
            });
        }

        function selectSession(sid) {
            selectedSessionId = sid;
            selectedUrl = null;
            
            var cards = document.querySelectorAll('.item-card');
            cards.forEach(function(c) { c.classList.remove('active'); });
            
            var sess = (rawData.sessions || []).find(function(s) { return s.id === sid; });
            var turns = (rawData.details && rawData.details[sid]) || [];

            document.getElementById('detailTitle').innerText = '会话推导时间线: ' + (sess ? sess.title : sid);
            document.getElementById('detailMeta').innerText = turns.length + ' 轮推进';
            
            var timelineBody = document.getElementById('timelineBody');
            timelineBody.innerHTML = '';
            
            turns.forEach(function(t) {
                var row = document.createElement('div');
                row.className = 'turn-item';
                var linksHtml = (t.links || []).map(function(l) {
                    return '<a href="' + l.url + '" target="_blank" class="link-pill">🔗 ' + l.url.substring(0, 45) + '...</a>';
                }).join('');
                
                row.innerHTML = '<div class="turn-badge">Turn ' + t.idx + '</div>' +
                    '<div class="turn-content">' +
                        '<div>' + (t.prompt || 'Agent 自动执行/探索步骤') + '</div>' +
                        (linksHtml ? '<div class="turn-links">' + linksHtml + '</div>' : '') +
                    '</div>';
                timelineBody.appendChild(row);
            });

            renderFocusedGraph(sess, turns);
        }

        function selectLink(url) {
            selectedUrl = url;
            selectedSessionId = null;

            var relatedSessions = [];
            for (var sid in (rawData.details || {})) {
                var turns = rawData.details[sid];
                turns.forEach(function(t) {
                    (t.links || []).forEach(function(l) {
                        if (l.url === url) {
                            var s = (rawData.sessions || []).find(function(item) { return item.id === sid; });
                            relatedSessions.push({
                                sid: sid,
                                title: s ? s.title : sid,
                                turn_idx: t.idx,
                                prompt: t.prompt,
                                ctx: l.ctx
                            });
                        }
                    });
                });
            }

            document.getElementById('detailTitle').innerText = '链接关联溯源: ' + url;
            document.getElementById('detailMeta').innerText = '在 ' + relatedSessions.length + ' 处轮次中被引用';

            var timelineBody = document.getElementById('timelineBody');
            timelineBody.innerHTML = '';
            
            relatedSessions.forEach(function(item) {
                var row = document.createElement('div');
                row.className = 'turn-item';
                row.innerHTML = '<div class="turn-badge" style="width: 120px;">' + (item.title.substring(0, 14) + '..') + '</div>' +
                    '<div class="turn-content">' +
                        '<div><b>第 ' + item.turn_idx + ' 轮</b>: ' + (item.prompt || '探索上下文') + '</div>' +
                        '<div style="color: #94a3b8; font-size: 11px; margin-top:2px;">上下文: ' + (item.ctx || '直接交互命中') + '</div>' +
                    '</div>';
                timelineBody.appendChild(row);
            });

            renderLinkCentricGraph(url, relatedSessions);
        }

        function renderFocusedGraph(sess, turns) {
            var nodes = [];
            var links = [];
            var nodeIds = new Set();

            var sNodeId = 'sess_root';
            nodes.push({ id: sNodeId, name: sess ? sess.title : 'Session', category: 'Session', symbolSize: 32, itemStyle: { color: '#6366f1' } });
            nodeIds.add(sNodeId);

            turns.forEach(function(t) {
                var tNodeId = 'turn_' + t.idx;
                var tName = 'T' + t.idx + ': ' + (t.prompt || '').substring(0, 15) + '...';
                nodes.push({ id: tNodeId, name: tName, category: 'Turn', symbolSize: 22, itemStyle: { color: '#06b6d4' } });
                nodeIds.add(tNodeId);
                links.push({ source: sNodeId, target: tNodeId, lineStyle: { width: 2, color: '#475569' } });

                (t.links || []).forEach(function(l, lIdx) {
                    var uNodeId = 'url_' + t.idx + '_' + lIdx;
                    var uColor = l.url.indexOf('feishu') !== -1 || l.url.indexOf('lark') !== -1 ? '#3b82f6' : (l.url.indexOf('byted') !== -1 ? '#f59e0b' : '#10b981');
                    nodes.push({ id: uNodeId, name: l.url.substring(0, 30) + '...', value: l.url, category: 'Link', symbolSize: 18, itemStyle: { color: uColor } });
                    links.push({ source: tNodeId, target: uNodeId, lineStyle: { type: 'dashed', color: '#94a3b8' } });
                });
            });

            setChartOption(nodes, links);
        }

        function renderLinkCentricGraph(url, related) {
            var nodes = [];
            var links = [];
            var nodeIds = new Set();

            var uNodeId = 'url_center';
            nodes.push({ id: uNodeId, name: url.substring(0, 35) + '...', value: url, category: 'Link', symbolSize: 32, itemStyle: { color: '#3b82f6' } });
            nodeIds.add(uNodeId);

            related.forEach(function(r) {
                var sNodeId = 'sess_' + r.sid;
                if (!nodeIds.has(sNodeId)) {
                    nodes.push({ id: sNodeId, name: r.title, category: 'Session', symbolSize: 26, itemStyle: { color: '#6366f1' } });
                    nodeIds.add(sNodeId);
                    links.push({ source: uNodeId, target: sNodeId, lineStyle: { width: 2, color: '#38bdf8' } });
                }
            });

            setChartOption(nodes, links);
        }

        function setChartOption(nodes, links) {
            chart.setOption({
                tooltip: {
                    formatter: function(p) { return p.dataType === 'node' ? '<b>[' + p.data.category + ']</b> ' + (p.data.value || p.data.name) : ''; }
                },
                series: [{
                    type: 'graph',
                    layout: 'force',
                    data: nodes,
                    links: links,
                    roam: true,
                    label: { show: true, position: 'right', color: '#cbd5e1', fontSize: 11 },
                    force: { repulsion: 180, edgeLength: [40, 90], gravity: 0.1 }
                }]
            });
        }

        window.addEventListener('resize', function() { chart && chart.resize(); });
        init();
    </script>
</body>
</html>`

func ExportNavigatorHTML(s *store.Store, outputPath string) error {
	data, err := s.GetStructuredGraphForExport()
	if err != nil {
		return err
	}

	dataBytes, err := json.Marshal(data)
	if err != nil {
		return err
	}

	htmlContent := strings.Replace(htmlTemplate, "__RAW_DATA_PLACEHOLDER__", string(dataBytes), 1)
	return os.WriteFile(outputPath, []byte(htmlContent), 0644)
}
