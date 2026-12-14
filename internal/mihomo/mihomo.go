package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"proxy-box/internal/clashscript"
)

const (
	AIGroupName          = "🤖 AI-IDE"
	AIAutoName           = "⚡ AI-Auto"
	speedTestGroupName   = clashscript.SpeedTestGroupName
	TestURL              = "http://www.gstatic.com/generate_204"
	groupDelayTimeoutMs  = 5000
	singleNodeDelayMs    = 5000
	controllerCallBudget = 10 * time.Second
)

var (
	// Restricted regions for Claude / Anthropic / Google Antigravity + subscription info pseudo-nodes
	restrictedNodeRe = regexp.MustCompile(`(?i)香港|🇭🇰|hong\s*kong|港\d|hktj|hkbn|hkix|hgc|hkt|澳门|🇲🇴|macau|macao|中国|大陆|🇨🇳|china|俄罗斯|🇷🇺|russia|白俄罗斯|伊朗|朝鲜|(?:^|[^a-z])(hk|mo|cn|ru|by|ir|kp)(?:[^a-z]|$)|剩余|流量|到期|官网|套餐|重置|订阅|网址|失联|群|邀请|距离|下次|说明|过期|维护|direct|reject|compatible|pass`)
	preferredNodeRe  = regexp.MustCompile(`(?i)美国|🇺🇸|united\s*states|日本|🇯🇵|japan|新加坡|🇸🇬|singapore|狮城|台湾|🇹🇼|taiwan|韩国|🇰🇷|korea|英国|🇬🇧|德国|🇩🇪|(?:^|[^a-z])(us|usa|jp|sg|tw|kr|uk|gb|de)(?:[^a-z]|$)`)
)

func IsRestrictedNodeName(name string) bool {
	return restrictedNodeRe.MatchString(strings.TrimSpace(name))
}

func IsPreferredNodeName(name string) bool {
	return preferredNodeRe.MatchString(strings.TrimSpace(name))
}

type Client struct {
	httpBase string
	secret   string
	testURL  string
	client   *http.Client

	mu           sync.Mutex
	nodeProvider map[string]string // node name -> provider name
}

// LiveNodeStatus summarizes the currently active proxy group and resolved leaf node in Mihomo.
type LiveNodeStatus struct {
	Connected       bool   `json:"connected"`
	IsolatedGroup   bool   `json:"isolatedGroup"` // true when dedicated 🤖 AI-IDE group exists
	GroupName       string `json:"groupName"`
	SelectedName    string `json:"selectedName"`
	ResolvedNode    string `json:"resolvedNode"`
	ResolvedDelayMs int    `json:"resolvedDelayMs"`
	Compliant       bool   `json:"compliant"`
	TotalNodes      int    `json:"totalNodes"`
	CompliantNodes  int    `json:"compliantNodes"`
	ExternalGroup   string `json:"externalGroup,omitempty"`
	ExternalNode    string `json:"externalNode,omitempty"`
}

// NodeOption is one selectable proxy in a Mihomo selector group.
type NodeOption struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	DelayMs    int    `json:"delayMs"`
	Alive      bool   `json:"alive"`
	Compliant  bool   `json:"compliant"`
	Preferred  bool   `json:"preferred"`
	IsAuto     bool   `json:"isAuto"`
	Selected   bool   `json:"selected"`
	ResolvedTo string `json:"resolvedTo,omitempty"`
	Provider   string `json:"provider,omitempty"`
	Untested   bool   `json:"untested"`
	// Speed fields are copied from the speedtest cache by the HTTP API.
	SpeedMBps   float64 `json:"speedMBps,omitempty"`
	SpeedTested bool    `json:"speedTested,omitempty"`
	SpeedError  string  `json:"speedError,omitempty"`
}

// NodeListResult is returned to the UI's independent node picker modal.
type NodeListResult struct {
	IsolatedGroup string       `json:"isolatedGroup"`
	CurrentSelect string       `json:"currentSelect"`
	ResolvedNode  string       `json:"resolvedNode"`
	ExternalGroup string       `json:"externalGroup,omitempty"`
	ExternalNode  string       `json:"externalNode,omitempty"`
	Nodes         []NodeOption `json:"nodes"`
	TotalCount    int          `json:"totalCount"`
	AliveCount    int          `json:"aliveCount"`
}

// OptimizeResult describes the outcome of an automatic optimal node selection pass.
type OptimizeResult struct {
	GroupName    string `json:"groupName"`
	SelectedNode string `json:"selectedNode"`
	DelayMs      int    `json:"delayMs"`
	TestedCount  int    `json:"testedCount"`
	AliveCount   int    `json:"aliveCount"`
	Switched     bool   `json:"switched"`
	Message      string `json:"message"`
	Ranking      []Rank `json:"ranking"`
	Reason       string `json:"reason"`
}

type proxyItem struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Now          string   `json:"now"`
	All          []string `json:"all"`
	Alive        bool     `json:"alive"`
	ProviderName string   `json:"provider-name,omitempty"`
	History      []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

type proxiesResponse struct {
	Proxies map[string]proxyItem `json:"proxies"`
}

type providersResponse struct {
	Providers map[string]struct {
		Proxies []proxyItem `json:"proxies"`
	} `json:"providers"`
}

// NewClient talks to the mihomo external controller over HTTP.
func NewClient(httpAddr, secret string) *Client {
	c := &Client{secret: strings.TrimSpace(secret)}
	addr := strings.TrimSpace(httpAddr)
	if addr == "" {
		return c
	}
	if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
		addr = "http://" + addr
	}
	c.httpBase = strings.TrimRight(addr, "/")
	c.client = &http.Client{
		Timeout: controllerCallBudget + 2*time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	}
	return c
}

// SetDelayTestURL overrides the probe URL. An empty value keeps TestURL.
func (c *Client) SetDelayTestURL(raw string) {
	if c == nil {
		return
	}
	c.testURL = strings.TrimSpace(raw)
}

func (c *Client) delayURL() string {
	if c != nil && c.testURL != "" {
		return c.testURL
	}
	return TestURL
}

func (c *Client) Available() bool {
	return c != nil && c.client != nil && c.httpBase != ""
}

func (c *Client) doRequest(ctx context.Context, method, path string, body []byte) ([]byte, int, error) {
	if !c.Available() {
		return nil, 0, fmt.Errorf("Mihomo 控制器不可用")
	}
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.httpBase+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	limit := int64(4 << 20)
	if path == "/connections" {
		limit = 16 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, resp.StatusCode, fmt.Errorf("内核返回数据过大")
	}
	return data, resp.StatusCode, err
}

func (c *Client) getProxies(ctx context.Context) (map[string]proxyItem, error) {
	data, status, err := c.doRequest(ctx, http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("HTTP %d", status)
	}
	var pr proxiesResponse
	if err := json.Unmarshal(data, &pr); err != nil {
		return nil, err
	}
	if pr.Proxies == nil {
		pr.Proxies = map[string]proxyItem{}
	}
	names := map[string]string{}
	if pdata, pstatus, perr := c.doRequest(ctx, http.MethodGet, "/providers/proxies", nil); perr == nil && pstatus >= 200 && pstatus < 300 {
		pr.Proxies, names = mergeProviderProxies(pr.Proxies, pdata)
	}
	c.setNodeProviders(names)
	return pr.Proxies, nil
}

func mergeProviderProxies(proxies map[string]proxyItem, body []byte) (map[string]proxyItem, map[string]string) {
	names := map[string]string{}
	var resp providersResponse
	if json.Unmarshal(body, &resp) != nil || len(resp.Providers) == 0 {
		return proxies, names
	}
	if proxies == nil {
		proxies = map[string]proxyItem{}
	}
	for _, prov := range resp.Providers {
		for i := range prov.Proxies {
			item := prov.Proxies[i]
			if item.Name == "" {
				continue
			}
			if item.ProviderName != "" {
				names[item.Name] = item.ProviderName
			}
			if exist, ok := proxies[item.Name]; ok {
				if exist.ProviderName == "" && item.ProviderName != "" {
					exist.ProviderName = item.ProviderName
					proxies[item.Name] = exist
				}
				continue
			}
			proxies[item.Name] = item
		}
	}
	return proxies, names
}

func (c *Client) setNodeProviders(names map[string]string) {
	c.mu.Lock()
	c.nodeProvider = names
	c.mu.Unlock()
}

func (c *Client) lookupProvider(nodeName string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nodeProvider[nodeName]
}

func (c *Client) selectProxy(ctx context.Context, groupName, targetName string) error {
	payload, _ := json.Marshal(map[string]string{"name": targetName})
	_, status, err := c.doRequest(ctx, http.MethodPut, "/proxies/"+url.PathEscape(groupName), payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("切换节点失败 (HTTP %d)", status)
	}
	return nil
}

func (c *Client) testGroupDelay(ctx context.Context, groupName string, timeoutMs int) (map[string]int, error) {
	q := fmt.Sprintf("/group/%s/delay?url=%s&timeout=%d", url.PathEscape(groupName), url.QueryEscape(c.delayURL()), timeoutMs)
	data, status, err := c.doRequest(ctx, http.MethodGet, q, nil)
	if err != nil {
		return nil, err
	}
	// Every node timed out. Mihomo answers 504 and omits the map.
	if status == http.StatusGatewayTimeout {
		return map[string]int{}, nil
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("群组测速返回 HTTP %d", status)
	}
	delays := map[string]int{}
	if len(bytes.TrimSpace(data)) == 0 {
		return delays, nil
	}
	if err := json.Unmarshal(data, &delays); err != nil {
		return nil, err
	}
	if delays == nil {
		delays = map[string]int{}
	}
	return delays, nil
}

// TestNodeDelay measures one node. Zero means the probe timed out or failed.
func (c *Client) TestNodeDelay(nodeName string) int {
	if c == nil || !c.Available() {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// Provider names are learned from the controller. The 404 fallback needs them.
	_, _ = c.getProxies(ctx)
	return c.testSingleNodeDelay(ctx, strings.TrimSpace(nodeName), singleNodeDelayMs)
}

func (c *Client) testSingleNodeDelay(ctx context.Context, nodeName string, timeoutMs int) int {
	q := fmt.Sprintf("/proxies/%s/delay?url=%s&timeout=%d", url.PathEscape(nodeName), url.QueryEscape(c.delayURL()), timeoutMs)
	data, status, err := c.doRequest(ctx, http.MethodGet, q, nil)
	if err != nil {
		return 0
	}
	if status == http.StatusNotFound {
		if provider := c.lookupProvider(nodeName); provider != "" {
			return c.testProviderNodeDelay(ctx, provider, nodeName, timeoutMs)
		}
		return 0
	}
	if status < 200 || status >= 300 {
		return 0
	}
	return decodeDelay(data)
}

func (c *Client) testProviderNodeDelay(ctx context.Context, provider, nodeName string, timeoutMs int) int {
	q := fmt.Sprintf("/providers/proxies/%s/%s/healthcheck?url=%s&timeout=%d",
		url.PathEscape(provider), url.PathEscape(nodeName), url.QueryEscape(c.delayURL()), timeoutMs)
	data, status, err := c.doRequest(ctx, http.MethodGet, q, nil)
	if err != nil || status != http.StatusOK {
		return 0
	}
	return decodeDelay(data)
}

func decodeDelay(data []byte) int {
	var res struct {
		Delay int `json:"delay"`
	}
	if json.Unmarshal(data, &res) != nil {
		return 0
	}
	return res.Delay
}

// ReloadConfig triggers a mihomo hot-reload through the HTTP controller.
func (c *Client) ReloadConfig() bool {
	if !c.Available() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, status, err := c.doRequest(ctx, http.MethodPut, "/configs?force=true", []byte(`{"path":""}`))
	return err == nil && status >= 200 && status < 300
}

// ReloadConfigPath hot-reloads an explicit config file. Mihomo keeps the same process.
func (c *Client) ReloadConfigPath(configPath string) error {
	if !c.Available() {
		return fmt.Errorf("未连接到 Mihomo 控制接口")
	}
	payload, err := json.Marshal(map[string]string{"path": configPath})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, status, err := c.doRequest(ctx, http.MethodPut, "/configs?force=true", payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("重载配置失败 (HTTP %d)", status)
	}
	return nil
}

// PatchMode switches rule, global, or direct without dropping open connections.
func (c *Client) PatchMode(mode string) error {
	if !c.Available() {
		return fmt.Errorf("未连接到 Mihomo 控制接口")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "rule", "global", "direct":
	default:
		return fmt.Errorf("不支持的模式 %s", mode)
	}
	payload, err := json.Marshal(map[string]string{"mode": mode})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, status, err := c.doRequest(ctx, http.MethodPatch, "/configs", payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("切换模式失败 (HTTP %d)", status)
	}
	return nil
}

// GetLiveStatus inspects Mihomo's active group, resolves nested groups to the actual leaf node,
// and reports whether it is compliant (non-HK/CN) along with its last known latency.
func (c *Client) GetLiveStatus() LiveNodeStatus {
	if !c.Available() {
		return LiveNodeStatus{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()

	proxies, err := c.getProxies(ctx)
	if err != nil || len(proxies) == 0 {
		return LiveNodeStatus{}
	}

	_, hasIsolated := proxies[AIGroupName]
	groupName := pickPrimaryGroup(proxies)
	extGroup := pickExternalGroup(proxies)
	extNode := ""
	if extGroup != "" {
		extNode, _ = resolveLeafNode(proxies, extGroup, 6)
	}
	if groupName == "" {
		return LiveNodeStatus{Connected: true, ExternalGroup: extGroup, ExternalNode: extNode}
	}

	grp := proxies[groupName]
	resolved, delayMs := resolveLeafNode(proxies, groupName, 6)

	totalLeaf, compliantLeaf := 0, 0
	for _, member := range grp.All {
		if m, ok := proxies[member]; ok && !isGroupType(m.Type) {
			totalLeaf++
			if !IsRestrictedNodeName(member) {
				compliantLeaf++
			}
		}
	}
	if totalLeaf == 0 {
		if autoGrp, ok := proxies[AIAutoName]; ok {
			for _, member := range autoGrp.All {
				totalLeaf++
				if !IsRestrictedNodeName(member) {
					compliantLeaf++
				}
			}
		}
	}

	return LiveNodeStatus{
		Connected:       true,
		IsolatedGroup:   hasIsolated,
		GroupName:       groupName,
		SelectedName:    grp.Now,
		ResolvedNode:    resolved,
		ResolvedDelayMs: delayMs,
		Compliant:       resolved != "" && !IsRestrictedNodeName(resolved),
		TotalNodes:      totalLeaf,
		CompliantNodes:  compliantLeaf,
		ExternalGroup:   extGroup,
		ExternalNode:    extNode,
	}
}

// ListAINodes returns all selectable nodes in CursorBox's isolated 🤖 AI-IDE group
// along with the external proxy client's own main group/node so the user can see both are independent.
func (c *Client) ListAINodes(runDelayTest bool) (*NodeListResult, error) {
	return c.ListGroupNodes(AIGroupName, runDelayTest)
}

// ListGroupNodes lists one selector group. 🤖 AI-IDE is probed through ⚡ AI-Auto when that group exists.
func (c *Client) ListGroupNodes(groupName string, runDelayTest bool) (*NodeListResult, error) {
	if !c.Available() {
		return nil, fmt.Errorf("未连接到内置内核控制接口，请确认内核已运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), controllerCallBudget)
	defer cancel()

	proxies, err := c.getProxies(ctx)
	if err != nil {
		return nil, err
	}
	grp, ok := proxies[groupName]
	if !ok {
		if groupName == AIGroupName {
			return nil, fmt.Errorf("当前配置尚未启用独立分组 %s", AIGroupName)
		}
		return nil, fmt.Errorf("代理组 %s 不存在", groupName)
	}

	var freshDelays map[string]int
	if runDelayTest {
		if d, err := c.testGroupDelay(ctx, delayProbeGroup(proxies, groupName), groupDelayTimeoutMs); err == nil {
			freshDelays = d
		}
		if updated, err := c.getProxies(ctx); err == nil && len(updated) > 0 {
			proxies = updated
			grp = proxies[groupName]
		}
	}

	resolvedNow, _ := resolveLeafNode(proxies, groupName, 6)
	extGroup := pickExternalGroup(proxies)
	extNode := ""
	if extGroup != "" {
		extNode, _ = resolveLeafNode(proxies, extGroup, 6)
	}
	isolated := ""
	if _, hasAI := proxies[AIGroupName]; hasAI {
		isolated = AIGroupName
	}

	nodes := make([]NodeOption, 0, len(grp.All))
	for _, member := range grp.All {
		p, ok := proxies[member]
		if !ok {
			continue
		}
		if isAutoGroupType(p.Type) {
			nodes = append(nodes, autoGroupOption(member, p, grp.Now, proxies, freshDelays))
			continue
		}
		if isGroupType(p.Type) {
			continue
		}
		delay, untested := probeDelay(member, p, freshDelays)
		nodes = append(nodes, NodeOption{
			Name:      member,
			Type:      p.Type,
			DelayMs:   delay,
			Alive:     nodeAlive(delay, untested, p.Alive),
			Compliant: !IsRestrictedNodeName(member),
			Preferred: IsPreferredNodeName(member),
			IsAuto:    false,
			Selected:  grp.Now == member,
			Provider:  p.ProviderName,
			Untested:  untested,
		})
	}

	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].IsAuto != nodes[j].IsAuto {
			return nodes[i].IsAuto
		}
		di, dj := nodes[i].DelayMs, nodes[j].DelayMs
		if di > 0 && dj > 0 {
			return di < dj
		}
		if (di > 0) != (dj > 0) {
			return di > 0
		}
		if nodes[i].Preferred != nodes[j].Preferred {
			return nodes[i].Preferred
		}
		return nodes[i].Name < nodes[j].Name
	})

	total, alive := countRealNodes(nodes)
	return &NodeListResult{
		IsolatedGroup: isolated,
		CurrentSelect: grp.Now,
		ResolvedNode:  resolvedNow,
		ExternalGroup: extGroup,
		ExternalNode:  extNode,
		Nodes:         nodes,
		TotalCount:    total,
		AliveCount:    alive,
	}, nil
}

// countRealNodes counts selectable proxies. Auto groups, DIRECT, and REJECT are excluded.
// A node is alive when its delay is greater than zero.
func countRealNodes(nodes []NodeOption) (total, alive int) {
	for _, n := range nodes {
		if n.IsAuto || isDirectOrReject(n.Name) {
			continue
		}
		total++
		if n.DelayMs > 0 {
			alive++
		}
	}
	return total, alive
}

func isDirectOrReject(name string) bool {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "DIRECT", "REJECT":
		return true
	default:
		return false
	}
}

// SelectAINode switches ONLY CursorBox's isolated 🤖 AI-IDE group to targetNode,
// strictly never touching the external proxy software's own main group.
func (c *Client) SelectAINode(targetNode string) (*LiveNodeStatus, error) {
	if err := c.SelectGroupNode(AIGroupName, targetNode); err != nil {
		return nil, err
	}
	live := c.GetLiveStatus()
	return &live, nil
}

// SelectGroupNode switches one selector group. Callers pass PROXY, 🤖 AI-IDE, or GLOBAL.
func (c *Client) SelectGroupNode(groupName, targetNode string) error {
	if !c.Available() {
		return fmt.Errorf("未连接到 Mihomo 控制接口")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	proxies, err := c.getProxies(ctx)
	if err != nil {
		return err
	}
	grp, ok := proxies[groupName]
	if !ok {
		if groupName == AIGroupName {
			return fmt.Errorf("尚未启用独立分组 %s", AIGroupName)
		}
		return fmt.Errorf("代理组 %s 不存在", groupName)
	}
	if !groupHasMember(grp.All, targetNode) {
		if groupName == AIGroupName {
			return fmt.Errorf("节点 %s 不在当前独立分组 %s 中", targetNode, AIGroupName)
		}
		return fmt.Errorf("节点 %s 不在代理组 %s 中", targetNode, groupName)
	}
	return c.selectProxy(ctx, groupName, targetNode)
}

func delayProbeGroup(proxies map[string]proxyItem, groupName string) string {
	if groupName == AIGroupName {
		if _, ok := proxies[AIAutoName]; ok {
			return AIAutoName
		}
	}
	return groupName
}

// autoGroupOption lists a URLTest or Fallback member so the UI can select it again.
// ⚡ AI-Auto keeps the fields ListAINodes already returned.
func autoGroupOption(name string, item proxyItem, selected string, proxies map[string]proxyItem, fresh map[string]int) NodeOption {
	resolved, delay := resolveLeafNode(proxies, name, 4)
	untested := delay <= 0 && fresh == nil && len(item.History) == 0
	if fresh != nil {
		if d := fresh[resolved]; d > 0 {
			delay = d
		} else {
			delay = 0
		}
		untested = false
	}
	opt := NodeOption{
		Name:       name,
		Type:       item.Type,
		DelayMs:    delay,
		Alive:      nodeAlive(delay, untested, item.Alive),
		Compliant:  !IsRestrictedNodeName(name),
		Preferred:  IsPreferredNodeName(name),
		IsAuto:     true,
		Selected:   selected == name,
		ResolvedTo: resolved,
		Untested:   untested,
	}
	if name == AIAutoName {
		opt.Type = "URLTest"
		opt.Compliant = true
		opt.Preferred = true
	}
	return opt
}

// nodeAlive reports a finished probe from its delay. An untested node keeps the controller flag.
func nodeAlive(delay int, untested, controllerAlive bool) bool {
	if untested {
		return delay > 0 || controllerAlive
	}
	return delay > 0
}

// probeDelay reads a group delay result. A nil map means the probe did not run.
// A present map omits dead nodes, and those count as a measured timeout.
func probeDelay(name string, item proxyItem, fresh map[string]int) (delay int, untested bool) {
	if fresh != nil {
		if d := fresh[name]; d > 0 {
			return d, false
		}
		return 0, false
	}
	if len(item.History) == 0 {
		return 0, true
	}
	return item.History[len(item.History)-1].Delay, false
}

func groupHasMember(all []string, name string) bool {
	for _, member := range all {
		if member == name {
			return true
		}
	}
	return false
}

// OptimizeBestNode is the CLI entry point for the dedicated channel.
func (c *Client) OptimizeBestNode() (*OptimizeResult, error) {
	return c.Optimize(context.Background(), PickOptions{Group: AIGroupName})
}

func (c *Client) testNodesConcurrently(ctx context.Context, nodes []string, timeoutMs int) map[string]int {
	results := make(map[string]int)
	var mu sync.Mutex
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup

	for _, n := range nodes {
		wg.Add(1)
		go func(nodeName string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			d := c.testSingleNodeDelay(ctx, nodeName, timeoutMs)
			if d > 0 {
				mu.Lock()
				results[nodeName] = d
				mu.Unlock()
			}
		}(n)
	}
	wg.Wait()
	return results
}

func pickPrimaryGroup(proxies map[string]proxyItem) string {
	if _, ok := proxies[AIGroupName]; ok {
		return AIGroupName
	}
	return pickExternalGroup(proxies)
}

// pickExternalGroup identifies the external proxy client's own primary Selector group (excluding 🤖 AI-IDE & GLOBAL).
func pickExternalGroup(proxies map[string]proxyItem) string {
	for _, common := range []string{"PROXY", "Proxy", "节点选择", "手动切换", "选择节点", "🚀 节点选择", "🔰 节点选择"} {
		if p, ok := proxies[common]; ok && p.Type == "Selector" && len(p.All) > 0 {
			return common
		}
	}
	var bestName string
	bestCount := -1
	for name, p := range proxies {
		if name == "GLOBAL" || name == AIGroupName || name == AIAutoName || name == speedTestGroupName || p.Type != "Selector" {
			continue
		}
		if len(p.All) > bestCount {
			bestCount = len(p.All)
			bestName = name
		}
	}
	return bestName
}

func collectLeafCandidates(proxies map[string]proxyItem, name string, depth int, seen map[string]bool, out *[]string) {
	if depth <= 0 || seen[name] {
		return
	}
	seen[name] = true
	p, ok := proxies[name]
	if !ok {
		return
	}
	if !isGroupType(p.Type) {
		if !IsRestrictedNodeName(name) {
			*out = append(*out, name)
		}
		return
	}
	for _, child := range p.All {
		collectLeafCandidates(proxies, child, depth-1, seen, out)
	}
}

func resolveLeafNode(proxies map[string]proxyItem, name string, depth int) (string, int) {
	curr := name
	for i := 0; i < depth; i++ {
		p, ok := proxies[curr]
		if !ok {
			return curr, 0
		}
		if !isGroupType(p.Type) || p.Now == "" {
			delay := 0
			if len(p.History) > 0 {
				delay = p.History[len(p.History)-1].Delay
			}
			return p.Name, delay
		}
		curr = p.Now
	}
	return curr, 0
}

func isGroupType(t string) bool {
	switch strings.ToLower(t) {
	case "selector", "urltest", "fallback", "loadbalance", "relay":
		return true
	}
	return false
}

func isAutoGroupType(t string) bool {
	switch strings.ToLower(t) {
	case "urltest", "fallback":
		return true
	}
	return false
}
