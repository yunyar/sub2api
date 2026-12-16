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
	}
	if root.Get("stream").Type == gjson.True {
		if maxTokens := root.Get("max_tokens"); maxTokens.Exists() && maxTokens.Type == gjson.Number && maxTokens.Int() == 0 {
			return "stream cannot be true when max_tokens is 0", false
		}
	}
	return "", true
}

// precheckAnthropicMessages 检查 messages 数组中上游一定会拒绝的结构。
func precheckAnthropicMessages(root gjson.Result) (string, bool) {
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
	pc := precheckContext{toolNames: toolNames, checkToolRefs: checkToolRefs, maxImagePixels: imageLimit}

	for i, msg := range list {
		if !msg.IsObject() {
			continue
		}
		if msg.Get("role").String() == "system" {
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
	switch blockType {
	case "text":
		if text := block.Get("text"); text.Type == gjson.String && strings.TrimSpace(text.String()) == "" {
			return "messages: text content blocks must contain non-whitespace text", false
		}
	case "tool_use", "server_tool_use":
		if input := block.Get("input"); input.Exists() && !input.IsObject() {
			return path + ".tool_use.input: Input should be an object", false
		}
	case "tool_reference":
		if pc.checkToolRefs {
			name := block.Get("tool_name").String()
			if _, ok := pc.toolNames[name]; name != "" && !ok {
				return fmt.Sprintf("Tool reference '%s' not found in available tools", name), false
			}
		}
	case "image":
		if text, ok := precheckBase64Image(block.Get("source"), path, pc.maxImagePixels); !ok {
			return text, false
		}
	case "document":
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
