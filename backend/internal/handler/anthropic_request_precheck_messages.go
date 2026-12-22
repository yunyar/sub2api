package handler

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"  // 注册 GIF 解码器，用于读取图片尺寸
	_ "image/jpeg" // 注册 JPEG 解码器
	_ "image/png"  // 注册 PNG 解码器（不注册 WebP：x/image/webp 有已知漏洞，WebP 图片跳过尺寸检查）
	"io"
	"strings"

	"github.com/tidwall/gjson"
)

// anthropicPrecheckMaxImagePixels 是 Claude 上游对单张图片宽高的硬上限。
const anthropicPrecheckMaxImagePixels = 8000

// 一个请求里图片超过 anthropicPrecheckManyImagesThreshold 张时，上游把单张宽高上限降到
// anthropicPrecheckManyImagesMaxPixels（上游原文 "for many-image requests: 3000 pixels"）。
const (
	anthropicPrecheckManyImagesThreshold = 20
	anthropicPrecheckManyImagesMaxPixels = 3000
)

// anthropicPrecheckMaxImageBytes 是上游对单张图片的大小上限（上游原文 "image exceeds 10 MB maximum"）。
// 这里按解码后的字节数判断：上游按 base64 长度还是解码后长度计算都不会比它更宽松，不会误拦。
const anthropicPrecheckMaxImageBytes = 10 << 20

// anthropicPrecheckImageHeaderBytes 是读取图片尺寸时保留的解码后前缀长度，
// 足以覆盖 PNG/GIF/WebP 头部和绝大多数 JPEG 的 SOF 段。
const anthropicPrecheckImageHeaderBytes = 256 << 10

// precheckAnthropicTopLevelShape 检查与 messages 无关的顶层取值。
func precheckAnthropicTopLevelShape(root gjson.Result) (string, bool) {
	if choice := root.Get("tool_choice"); choice.Exists() && !choice.IsObject() {
		return "tool_choice: Input should be an object", false
	} else if choice.IsObject() {
		// 只有 type=tool 才带 name；auto / any / none 带 name 时上游按多余字段拒绝。
		switch choiceType := choice.Get("type").String(); choiceType {
		case "auto", "any", "none":
			if choice.Get("name").Exists() {
				return "tool_choice." + choiceType + ".name: Extra inputs are not permitted", false
			}
		}
	}
	if root.Get("stream").Type == gjson.True {
		if maxTokens := root.Get("max_tokens"); maxTokens.Exists() && maxTokens.Type == gjson.Number && maxTokens.Int() == 0 {
			return "stream cannot be true when max_tokens is 0", false
		}
	}
	return "", true
}

// precheckAnthropicMessages 检查 messages 数组中上游一定会拒绝的结构。
func precheckAnthropicMessages(root gjson.Result, anthropicBeta string) (string, bool) {
	messages := root.Get("messages")
	if !messages.IsArray() {
		return "", true
	}
	list := messages.Array()
	toolNames, checkToolRefs := precheckToolNameSet(root)
	imageLimit := anthropicPrecheckMaxImagePixels
	if countAnthropicImages(list) > anthropicPrecheckManyImagesThreshold {
		imageLimit = anthropicPrecheckManyImagesMaxPixels
	}
	pc := precheckContext{
		toolNames:      toolNames,
		checkToolRefs:  checkToolRefs,
		maxImagePixels: imageLimit,
		mcpBeta:        strings.Contains(strings.ToLower(anthropicBeta), "mcp-client-"),
	}

	for i, msg := range list {
		if !msg.IsObject() {
			continue
		}
		role := msg.Get("role")
		if !role.Exists() {
			return fmt.Sprintf("messages.%d.role: Field required", i), false
		}
		switch role.String() {
		case "user", "assistant", "system":
		default:
			if role.Type == gjson.String {
				return fmt.Sprintf(`messages: Unexpected role "%s". Allowed roles are "user", "assistant" or "system"`, role.String()), false
			}
			return "", true
		}
		if role.String() == "user" && i > 0 {
			if text, ok := precheckToolResultPairing(list[i-1], msg, i); !ok {
				return text, false
			}
		}
		if role.String() == "system" {
			if text, ok := precheckSystemMessage(list, i); !ok {
				return text, false
			}
		}
		content := msg.Get("content")
		if !content.IsArray() {
			continue
		}
		for j, block := range content.Array() {
			if text, ok := precheckContentBlock(block, fmt.Sprintf("messages.%d.content.%d", i, j), pc, 0); !ok {
				return text, false
			}
		}
	}
	return "", true
}

// precheckSystemMessage 校验对话中的 system 角色消息。
// 规则来自上游 400 原文：首条只能是 directive-only 形式（content 为空数组并带 output_config）；
// 中途的 system 消息必须有内容，必须跟在 user 或以服务端工具结果结尾的 assistant 之后，
// 并且后面只能是 assistant 或数组结尾。
func precheckSystemMessage(list []gjson.Result, i int) (string, bool) {
	msg := list[i]
	content := msg.Get("content")
	directiveOnly := content.IsArray() && len(content.Array()) == 0 && msg.Get("output_config").Exists()
	if directiveOnly {
		return "", true
	}
	empty := (content.Type == gjson.String && strings.TrimSpace(content.String()) == "") ||
		(content.IsArray() && len(content.Array()) == 0) || !content.Exists()
	if empty {
		return fmt.Sprintf("messages.%d: system content must contain at least one block", i), false
	}
	if i == 0 {
		return "messages.0: use the top-level 'system' parameter for the initial system prompt", false
	}
	if !precheckSystemPredecessorAllowed(list[i-1]) {
		return fmt.Sprintf("messages.%d: role 'system' must follow a 'user' message or an 'assistant' message ending in a server tool result", i), false
	}
	if i+1 < len(list) && list[i+1].Get("role").String() != "assistant" {
		return fmt.Sprintf("messages.%d: role 'system' must precede an 'assistant' message or end the array", i), false
	}
	return "", true
}

func precheckSystemPredecessorAllowed(prev gjson.Result) bool {
	switch prev.Get("role").String() {
	case "user":
		return true
	case "assistant":
		blocks := prev.Get("content")
		if !blocks.IsArray() {
			return false
		}
		arr := blocks.Array()
		if len(arr) == 0 {
			return false
		}
		last := arr[len(arr)-1].Get("type").String()
		// 服务端工具结果形如 web_search_tool_result；客户端工具的 tool_result 不算。
		return strings.HasSuffix(last, "_tool_result")
	default:
		return false
	}
}

// precheckToolNameSet 收集 tools 中声明的名称。存在 MCP 工具集时，
// 引用的工具名来自远端 MCP 服务，本地无法确认，返回 false 跳过引用检查。
func precheckToolNameSet(root gjson.Result) (map[string]struct{}, bool) {
	if mcp := root.Get("mcp_servers"); mcp.IsArray() && len(mcp.Array()) > 0 {
		return nil, false
	}
	names := map[string]struct{}{}
	tools := root.Get("tools")
	if !tools.IsArray() {
		return names, true
	}
	for _, tool := range tools.Array() {
		if strings.HasPrefix(tool.Get("type").String(), "mcp_toolset") {
			return nil, false
		}
		if name := tool.Get("name").String(); name != "" {
			names[name] = struct{}{}
		}
	}
	return names, true
}

// precheckContext 是一次 messages 检查共享的上下文。
type precheckContext struct {
	toolNames      map[string]struct{}
	checkToolRefs  bool
	maxImagePixels int
	mcpBeta        bool
}

// precheckToolResultPairing 校验 user 消息中的 tool_result 都能在紧邻的上一条 assistant
// 消息里找到同 id 的 tool_use。上一条不是 assistant 时（连续 user 会被上游合并）不检查。
func precheckToolResultPairing(prev, msg gjson.Result, index int) (string, bool) {
	if prev.Get("role").String() != "assistant" {
		return "", true
	}
	content := msg.Get("content")
	if !content.IsArray() {
		return "", true
	}
	var toolUseIDs map[string]struct{}
	for j, block := range content.Array() {
		if block.Get("type").String() != "tool_result" {
			continue
		}
		id := block.Get("tool_use_id")
		if id.Type != gjson.String || id.String() == "" {
			continue
		}
		if toolUseIDs == nil {
			toolUseIDs = map[string]struct{}{}
			if prevContent := prev.Get("content"); prevContent.IsArray() {
				for _, prevBlock := range prevContent.Array() {
					if prevBlock.Get("type").String() == "tool_use" {
						toolUseIDs[prevBlock.Get("id").String()] = struct{}{}
					}
				}
			}
		}
		if _, ok := toolUseIDs[id.String()]; !ok {
			return fmt.Sprintf("messages.%d.content.%d: unexpected `tool_use_id` found in `tool_result` blocks: %s. Each `tool_result` block must have a corresponding `tool_use` block in the previous message.", index, j, id.String()), false
		}
	}
	return "", true
}

// countAnthropicImages 统计 messages 中的图片块数量（含 tool_result 内嵌图片）。
func countAnthropicImages(list []gjson.Result) int {
	var walk func(block gjson.Result, depth int) int
	walk = func(block gjson.Result, depth int) int {
		if !block.IsObject() || depth > 4 {
			return 0
		}
		switch block.Get("type").String() {
		case "image":
			return 1
		case "tool_result":
			n := 0
			if inner := block.Get("content"); inner.IsArray() {
				for _, child := range inner.Array() {
					n += walk(child, depth+1)
				}
			}
			return n
		}
		return 0
	}
	total := 0
	for _, msg := range list {
		if content := msg.Get("content"); content.IsArray() {
			for _, block := range content.Array() {
				total += walk(block, 0)
			}
		}
	}
	return total
}

// anthropicPrecheckForeignContentTypes 是 OpenAI Chat / Responses 协议的内容块类型。
// Claude 原生 /v1/messages 一律返回 "Input tag '<type>' found using 'type' does not match
// any of the expected tags"，Anthropic 链路不会改写它们，转发上游只会白白消耗账号请求。
var anthropicPrecheckForeignContentTypes = map[string]struct{}{
	"image_url":   {},
	"input_text":  {},
	"input_image": {},
	"input_file":  {},
	"input_audio": {},
	"output_text": {},
	"refusal":     {},
	"file":        {},
	"audio":       {},
	"video_url":   {},
}

// anthropicPrecheckExpectedContentTags 取自上游 400 原文。
const anthropicPrecheckExpectedContentTags = "'bash_code_execution_tool_result', 'code_execution_tool_result', 'connector_text', 'container_upload', 'document', 'image', 'mid_conv_system', 'redacted_thinking', 'search_result', 'server_tool_use', 'text', 'text_editor_code_execution_tool_result', 'thinking', 'tool_result', 'tool_search_tool_result', 'tool_use', 'web_fetch_tool_result', 'web_search_tool_result'"

func precheckContentBlock(block gjson.Result, path string, pc precheckContext, depth int) (string, bool) {
	if !block.IsObject() || depth > 4 {
		return "", true
	}
	blockType := block.Get("type").String()
	if _, foreign := anthropicPrecheckForeignContentTypes[blockType]; foreign {
		return fmt.Sprintf("%s: Input tag '%s' found using 'type' does not match any of the expected tags: %s", path, blockType, anthropicPrecheckExpectedContentTags), false
	}
	// MCP 连接器的内容块只有带 mcp-client beta 时才被上游识别。
	if (blockType == "mcp_tool_use" || blockType == "mcp_tool_result") && !pc.mcpBeta {
		return fmt.Sprintf("%s: Input tag '%s' found using 'type' does not match any of the expected tags: %s", path, blockType, anthropicPrecheckExpectedContentTags), false
	}
	switch blockType {
	case "text":
		if text := block.Get("text"); text.Type == gjson.String && strings.TrimSpace(text.String()) == "" {
			return "messages: text content blocks must contain non-whitespace text", false
		}
	case "tool_use", "server_tool_use":
		if input := block.Get("input"); input.Exists() && !input.IsObject() {
			return path + ".tool_use.input: Input should be an object", false
		}
		if name := block.Get("name"); blockType == "tool_use" && name.Type == gjson.String && name.String() == "" {
			return path + ".tool_use.name: String should have at least 1 character", false
		}
	case "tool_reference":
		if text, ok := precheckToolReference(block, pc); !ok {
			return text, false
		}
	case "tool_search_tool_result":
		// 工具搜索结果形如 content.tool_references[].tool_name，引用的工具同样必须已声明。
		if refs := block.Get("content.tool_references"); refs.IsArray() {
			for _, ref := range refs.Array() {
				if text, ok := precheckToolReference(ref, pc); !ok {
					return text, false
				}
			}
		}
	case "image":
		if text, ok := precheckURLSource(block.Get("source")); !ok {
			return text, false
		}
		if text, ok := precheckBase64Image(block.Get("source"), path, pc.maxImagePixels); !ok {
			return text, false
		}
	case "document":
		if text, ok := precheckURLSource(block.Get("source")); !ok {
			return text, false
		}
		if text, ok := precheckBase64Document(block.Get("source"), path); !ok {
			return text, false
		}
	case "tool_result":
		if inner := block.Get("content"); inner.IsArray() {
			for k, child := range inner.Array() {
				if text, ok := precheckContentBlock(child, fmt.Sprintf("%s.content.%d", path, k), pc, depth+1); !ok {
					return text, false
				}
			}
		}
	}
	return "", true
}

func precheckToolReference(ref gjson.Result, pc precheckContext) (string, bool) {
	if !pc.checkToolRefs || !ref.IsObject() {
		return "", true
	}
	name := ref.Get("tool_name").String()
	if _, ok := pc.toolNames[name]; name != "" && !ok {
		return fmt.Sprintf("Tool reference '%s' not found in available tools", name), false
	}
	return "", true
}

// precheckURLSource 拒绝 http:// 等非 HTTPS 的 URL 图片/文档来源（上游只抓取 HTTPS）。
func precheckURLSource(source gjson.Result) (string, bool) {
	if !source.IsObject() || source.Get("type").String() != "url" {
		return "", true
	}
	url := source.Get("url")
	if url.Type != gjson.String {
		return "", true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(url.String())), "http://") {
		return "Only HTTPS URLs are supported.", false
	}
	return "", true
}

// sniffAnthropicImageMediaType 按文件头识别图片真实类型，无法识别时返回空串。
func sniffAnthropicImageMediaType(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return "image/gif"
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}

// precheckBase64Image 校验 base64 图片：数据必须是合法 base64，解码后不超过 10 MB，
// 宽高不超过 maxPixels。只读取解码后的头部判断尺寸，无法识别的格式交给上游处理。
func precheckBase64Image(source gjson.Result, path string, maxPixels int) (string, bool) {
	if !source.IsObject() || source.Get("type").String() != "base64" {
		return "", true
	}
	if mediaType := source.Get("media_type"); mediaType.Exists() {
		if _, ok := anthropicPrecheckImageMediaTypes[mediaType.String()]; !ok || mediaType.Type != gjson.String {
			return path + ".image.source.base64.media_type: Input should be 'image/jpeg', 'image/png', 'image/gif' or 'image/webp'", false
		}
	}
	data := source.Get("data")
	if data.Type != gjson.String {
		return "", true
	}
	header := &cappedBuffer{limit: anthropicPrecheckImageHeaderBytes}
	decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(data.String()))
	if _, err := io.Copy(header, decoder); err != nil {
		return path + ".image.source.base64: invalid base64 data", false
	}
	if header.total > anthropicPrecheckMaxImageBytes {
		return fmt.Sprintf("%s.image.source.base64: image exceeds 10 MB maximum: %d bytes > %d bytes", path, header.total, anthropicPrecheckMaxImageBytes), false
	}
	if declared := source.Get("media_type").String(); declared != "" {
		if actual := sniffAnthropicImageMediaType(header.buf.Bytes()); actual != "" && actual != declared {
			return fmt.Sprintf("%s.image.source.base64: The image was specified using the %s media type, but the image appears to be a %s image", path, declared, actual), false
		}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(header.buf.Bytes()))
	if err != nil {
		return "", true
	}
	if cfg.Width > maxPixels || cfg.Height > maxPixels {
		if maxPixels < anthropicPrecheckMaxImagePixels {
			return fmt.Sprintf("%s.image.source.base64.data: At least one of the image dimensions exceed max allowed size for many-image requests: %d pixels", path, maxPixels), false
		}
		return fmt.Sprintf("%s.image.source.base64.data: At least one of the image dimensions exceed max allowed size: %d pixels", path, maxPixels), false
	}
	return "", true
}

var anthropicPrecheckImageMediaTypes = map[string]struct{}{
	"image/jpeg": {}, "image/png": {}, "image/gif": {}, "image/webp": {},
}

// anthropicPrecheckPDFHeaderWindow 是 PDF 文件头 "%PDF-" 允许出现的最大偏移（PDF 规范允许前面有少量垃圾字节）。
const anthropicPrecheckPDFHeaderWindow = 1024

// precheckBase64Document 校验 base64 文档：上游只接受 application/pdf，数据必须是合法 base64
// 且以 PDF 文件头开始。其他来源（text / content / url / file）交给上游处理。
func precheckBase64Document(source gjson.Result, path string) (string, bool) {
	if !source.IsObject() || source.Get("type").String() != "base64" {
		return "", true
	}
	if mediaType := source.Get("media_type"); mediaType.Type == gjson.String && mediaType.String() != "application/pdf" {
		return path + ".document.source.base64.media_type: Input should be 'application/pdf'", false
	}
	data := source.Get("data")
	if data.Type != gjson.String {
		return "", true
	}
	invalid := path + ".pdf.source.base64.data: The PDF specified was not valid."
	header := &cappedBuffer{limit: anthropicPrecheckPDFHeaderWindow}
	if _, err := io.Copy(header, base64.NewDecoder(base64.StdEncoding, strings.NewReader(data.String()))); err != nil {
		return invalid, false
	}
	if !bytes.Contains(header.buf.Bytes(), []byte("%PDF-")) {
		return invalid, false
	}
	return "", true
}

// cappedBuffer 只保留写入数据的前 limit 字节，其余丢弃，用于流式校验大图。
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
	total int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.total += len(p)
	if remain := b.limit - b.buf.Len(); remain > 0 {
		if len(p) <= remain {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:remain])
		}
	}
	return len(p), nil
}
