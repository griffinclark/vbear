// The agent server exposes the effective harness for a workspace to Codex and
// Claude Code over MCP stdio, and builds their SessionStart context. It is
// read-only: it never writes the checkout or the library catalog.
package harness

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const agentGuidance = "Apply the selected vbear operating instructions in this workspace. Resolve portable " +
	"references such as lifecycle.md, philosophy/README.md and project.md through the vbear read_document tool, " +
	"and skills through list_skills and read_skill. Repository-scoped project rules, skills, documents and tools come " +
	"from the repository extension stored in vbear. Shared extensions are reusable rules the user switched on for this " +
	"project; when rules differ, the project's own rules win, then its shared extensions, then the general harness. Run harness tools with `vbear tool NAME [ARGS]` from the checkout; " +
	"never look for .agent-harness/tools in the repository. When describing the active harness use the reported " +
	"selection mode, version and digest."

const maxMCPLine = 128 * 1024

var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}
var digestArg = regexp.MustCompile(`^[0-9a-f]{64}$`)

func mcpTool(name, description string, params map[string]any, required ...string) map[string]any {
	props := map[string]any{"workspace": map[string]any{
		"type": "string", "minLength": 1,
		"description": "Absolute working directory of the active project. Always supply this in desktop sessions.",
	}}
	for k, v := range params {
		props[k] = v
	}
	if required == nil {
		required = []string{}
	}
	return map[string]any{
		"name": name, "description": description,
		"inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
	}
}

var digestParam = map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$",
	"description": "Optional release digest returned by get_harness. The call fails if the effective release changed."}

var agentTools = []map[string]any{
	mcpTool("get_harness", "Resolve the active project pin or personal harness and its repository extension, and read the operating instructions and project rules.", nil),
	mcpTool("list_skills", "List skills available in this project's selected vbear harness and repository extension.", map[string]any{"digest": digestParam}),
	mcpTool("read_skill", "Read a named skill from the selected harness or repository extension.", map[string]any{
		"name": map[string]any{"type": "string", "minLength": 1, "description": "Exact skill name from list_skills."}, "digest": digestParam}, "name"),
	mcpTool("list_documents", "List document paths in the selected harness and repository extension, optionally below a prefix.", map[string]any{
		"prefix": map[string]any{"type": "string", "minLength": 1, "description": "Optional path prefix such as philosophy/, documents/ or extensions/."}, "digest": digestParam}),
	mcpTool("read_document", "Read a document belonging to the selected harness or repository extension.", map[string]any{
		"path": map[string]any{"type": "string", "minLength": 1, "description": "Relative document path, such as lifecycle.md, project.md or documents/rules.md."}, "digest": digestParam}, "path"),
	mcpTool("list_tools", "List harness tools runnable with `vbear tool NAME` in this project.", map[string]any{"digest": digestParam}),
}

// AgentDispatch runs one read-only agent tool call.
func (l Library) AgentDispatch(tool string, args map[string]string) (map[string]any, error) {
	workspace := args["workspace"]
	if workspace == "" {
		workspace = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	if workspace == "" {
		workspace, _ = os.Getwd()
	}
	sel, err := l.Select(workspace)
	if err != nil {
		return nil, err
	}
	return sel.dispatch(tool, args)
}

func (sel Selection) dispatch(tool string, args map[string]string) (map[string]any, error) {
	if d, ok := args["digest"]; ok && d != sel.Digest {
		return nil, errors.New("the selected harness changed. Call get_harness again")
	}
	out := map[string]any{"mode": sel.Mode, "workspace": sel.Workspace, "name": sel.Name, "version": sel.Version, "digest": sel.Digest}
	if sel.Extension != nil {
		out["repository"] = map[string]any{"id": sel.Repository, "version": sel.Extension.Version, "digest": sel.ExtensionDigest}
	}
	if len(sel.Extensions) > 0 {
		active := []map[string]any{}
		for _, ext := range sel.Extensions {
			row := map[string]any{"name": ext.Name, "title": ext.Title, "version": ext.Version, "digest": ext.Digest}
			if p, content := ext.rules(); p != "" && tool == "get_harness" {
				row["rules"], row["instructions"] = p, content
			}
			active = append(active, row)
		}
		out["extensions"] = active
	}
	files := sel.Files()
	switch tool {
	case "get_harness":
		out["guidance"] = agentGuidance
		out["instructions"] = files["AGENTS.md"].Content
		if p, ok := files["project.md"]; ok {
			out["project_instructions"] = p.Content
		}
		out["tools"] = sortedKeys(sel.Tools())
		return out, nil
	case "list_skills":
		skills := sel.Skills()
		out["skills"] = sortedKeys(skills)
		repo, shared := []string{}, []string{}
		for _, n := range sortedKeys(skills) {
			if skills[n] == "repository" {
				repo = append(repo, n)
			} else if skills[n] != "primary" {
				shared = append(shared, n)
			}
		}
		out["repository_skills"], out["extension_skills"] = repo, shared
		descriptions := map[string]string{}
		for name := range skills {
			descriptions[name] = skillDescription(files[skillPath(name)].Content)
		}
		out["descriptions"] = descriptions
		return out, nil
	case "read_skill":
		name := args["name"]
		if _, ok := sel.Skills()[name]; !ok {
			return nil, errors.New("unknown skill for this harness. Call list_skills")
		}
		p := skillPath(name)
		out["path"], out["source"], out["content"] = p, files[p].Source, files[p].Content
		return out, nil
	case "list_documents":
		prefix := args["prefix"]
		paths := []string{}
		for p := range files {
			if strings.HasPrefix(p, prefix) && !isSkillSource(p) {
				paths = append(paths, p)
			}
		}
		sort.Strings(paths)
		out["documents"] = paths
		return out, nil
	case "read_document":
		p := strings.TrimPrefix(args["path"], "./")
		f, ok := files[p]
		if !ok {
			return nil, errors.New("this path does not belong to the selected harness or repository extension")
		}
		out["path"], out["source"], out["content"] = p, f.Source, f.Content
		return out, nil
	case "list_tools":
		out["tools"] = sel.ListTools()
		out["usage"] = "vbear tool NAME [ARGS] from inside the checkout"
		return out, nil
	}
	return nil, errors.New("unknown vbear tool")
}

// Claude Code replaces a hook's context with a short preview above 10,000
// characters, so it runs one hook for each part. Codex takes the whole context
// from one hook that raises its own limit, which it counts in tokens of about
// 4 bytes. Sizes here are bytes, which are never fewer than characters.
const (
	hookParts      = 4
	hookPartSize   = 9800
	hookHeaderSize = 200
	codexHookLimit = hookParts * hookPartSize / 4
)

const hookCutNote = "\n\nThe startup context is cut here because it is too long. Required before acting: call get_harness and read the rest of the instructions."

// splitContext cuts text into at most hookParts parts that join back into it,
// between paragraphs or lines where it can. Text beyond the last part gives way
// to a note that says how to read it.
func splitContext(text string) []string {
	if len(text) <= hookPartSize {
		return []string{text}
	}
	const room = hookPartSize - hookHeaderSize
	cut := func(s string, size int) int {
		for _, end := range []string{"\n\n", "\n"} {
			if i := strings.LastIndex(s[:size], end); i > size/2 {
				return i + len(end)
			}
		}
		for size > 0 && !utf8.RuneStart(s[size]) {
			size--
		}
		return size
	}
	parts := []string{}
	for len(text) > room {
		if len(parts) == hookParts-1 {
			return append(parts, text[:cut(text, room-len(hookCutNote))]+hookCutNote)
		}
		i := cut(text, room)
		parts, text = append(parts, text[:i]), text[i:]
	}
	return append(parts, text)
}

// HookContext returns the SessionStart context that agents receive in workspace.
func (l Library) HookContext(workspace string) string {
	return strings.Join(splitContext(l.startupContext(workspace)), "")
}

// hookPart returns one numbered part of the context, or "" past the last one.
func (l Library) hookPart(workspace string, part int) string {
	parts := splitContext(l.startupContext(workspace))
	if part > len(parts) {
		return ""
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return fmt.Sprintf("Part %d of %d of the vbear startup context. Each part is a separate message and may arrive out of order. Apply all of them.\n\n%s", part, len(parts), parts[part-1])
}

func (l Library) startupContext(workspace string) string {
	sel, err := l.Select(workspace)
	var data map[string]any
	if err == nil {
		data, err = sel.dispatch("get_harness", nil)
	}
	if err != nil {
		return "vbear could not load the selected harness: " + err.Error()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "vbear startup context\nActive %s harness: %s | %s | %s\nWorkspace: %s\n", data["mode"], data["name"], data["version"], data["digest"], data["workspace"])
	if repo, ok := data["repository"].(map[string]any); ok {
		fmt.Fprintf(&b, "Repository extension: %s | %s | %s\n", repo["id"], repo["version"], repo["digest"])
	}
	if _, ok := data["project_instructions"].(string); ok {
		b.WriteString("Required before acting: read this repository's project rules with read_document path project.md (the instructions below call it the project contract).\n")
	}
	// This stays near the top because it changes how to read the rest.
	if len(sel.Extensions) > 0 {
		b.WriteString("Shared extensions on for this project. Where rules differ, the project's own rules win, then these, then the general harness below:\n")
		for _, ext := range sel.Extensions {
			fmt.Fprintf(&b, "- %s (%s %s).", ext.Title, ext.Name, ext.Version)
			if p, _ := ext.rules(); p != "" {
				fmt.Fprintf(&b, " Required before acting: read_document path %s.", p)
			}
			if ext.Brief != "" {
				b.WriteString(" " + ext.Brief)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString(sel.addedSkills())
	if tools, ok := data["tools"].([]string); ok && len(tools) > 0 {
		fmt.Fprintf(&b, "Harness tools (run with `vbear tool NAME`): %s\n", strings.Join(tools, ", "))
	}
	fmt.Fprintf(&b, "%s\n\n%s", data["guidance"], data["instructions"])
	return b.String()
}

const (
	maxAddedSkills      = 20
	maxSkillDescription = 200
)

// addedSkills lists the skills that this project has beyond the general
// harness. An agent finds a skill by its description, and Claude Code and Codex
// list only the general harness's skills themselves.
func (sel Selection) addedSkills() string {
	files, skills, names := sel.Files(), sel.Skills(), []string{}
	for _, name := range sortedKeys(skills) {
		if skills[name] != "primary" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Skills added for this project (read_skill NAME before using one):\n")
	for i, name := range names {
		if i == maxAddedSkills {
			fmt.Fprintf(&b, "- and %d more; call list_skills to see them\n", len(names)-i)
			break
		}
		b.WriteString("- " + name)
		if text := []rune(skillDescription(files[skillPath(name)].Content)); len(text) > maxSkillDescription {
			b.WriteString(": " + strings.TrimSpace(string(text[:maxSkillDescription])) + "…")
		} else if len(text) > 0 {
			b.WriteString(": " + string(text))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func skillPath(name string) string { return "skills/" + name + "/SKILL.md" }

// skillDescription returns a skill's description on one line. It is empty when
// the file has none.
func skillDescription(content string) string {
	header, _ := parseSkillHeader(content)
	return strings.Join(strings.Fields(header.Description), " ")
}

// ServeAgentHook reads a SessionStart payload and writes the hook response.
// It never fails the host's session start: unreadable input falls back to the
// process working directory, and selection errors become the context text.
// Part 0 is the whole context.
func (l Library) ServeAgentHook(in io.Reader, out io.Writer, part int) error {
	data, _ := io.ReadAll(io.LimitReader(in, 1<<20))
	var payload map[string]any
	if len(strings.TrimSpace(string(data))) > 0 {
		_ = json.Unmarshal(data, &payload)
	}
	if event, ok := payload["hook_event_name"].(string); ok && event != "SessionStart" {
		return nil
	}
	workspace, _ := payload["cwd"].(string)
	if workspace == "" || !filepath.IsAbs(workspace) {
		workspace, _ = os.Getwd()
	}
	var text string
	if part == 0 {
		text = l.HookContext(workspace)
	} else if text = l.hookPart(workspace, part); text == "" {
		return nil
	}
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "SessionStart", "additionalContext": text}})
}

type agentSession struct {
	l       Library
	version string
}

func rpcError(id any, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}

func checkAgentArgs(tool map[string]any, raw any) (map[string]string, error) {
	values, ok := raw.(map[string]any)
	if raw == nil {
		values, ok = map[string]any{}, true
	}
	if !ok {
		return nil, errors.New("arguments must be an object")
	}
	schema := tool["inputSchema"].(map[string]any)
	props := schema["properties"].(map[string]any)
	args := map[string]string{}
	for k, v := range values {
		if _, known := props[k]; !known {
			return nil, errors.New("unexpected tool argument " + k)
		}
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) {
			return nil, errors.New(k + " must be a nonblank string")
		}
		args[k] = s
	}
	for _, k := range schema["required"].([]string) {
		if _, ok := args[k]; !ok {
			return nil, errors.New("missing argument: " + k)
		}
	}
	if w, ok := args["workspace"]; ok && !filepath.IsAbs(w) {
		return nil, errors.New("workspace must be an absolute directory path")
	}
	if d, ok := args["digest"]; ok && !digestArg.MatchString(d) {
		return nil, errors.New("digest must be a lowercase SHA-256 digest")
	}
	return args, nil
}

func (s *agentSession) respond(request map[string]any) map[string]any {
	if request["jsonrpc"] != "2.0" {
		return rpcError(nil, -32600, "Invalid JSON-RPC request")
	}
	method, ok := request["method"].(string)
	if !ok {
		if _, hasMethod := request["method"]; !hasMethod {
			if _, r := request["result"]; r {
				return nil
			}
			if _, e := request["error"]; e {
				return nil
			}
		}
		return rpcError(nil, -32600, "Invalid request method")
	}
	id, hasID := request["id"]
	if !hasID {
		return nil
	}
	switch id.(type) {
	case json.Number, string:
	default:
		return rpcError(nil, -32600, "Invalid request ID")
	}
	params, ok := request["params"].(map[string]any)
	if request["params"] == nil {
		params, ok = map[string]any{}, true
	}
	if !ok {
		return rpcError(id, -32602, "Expected an object for params")
	}
	var result map[string]any
	switch {
	case method == "initialize":
		version, _ := params["protocolVersion"].(string)
		if version == "" {
			return rpcError(id, -32602, "Expected protocolVersion")
		}
		s.version = mcpVersions[0]
		for _, v := range mcpVersions {
			if v == version {
				s.version = v
			}
		}
		result = map[string]any{
			"protocolVersion": s.version,
			"serverInfo":      map[string]any{"name": "vbear", "version": "2.0.0"},
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"instructions":    "Use get_harness with the active project directory to resolve its pin or personal release and repository extension. Run harness tools with `vbear tool NAME`.",
		}
	case method == "ping":
		result = map[string]any{}
	case s.version == "":
		return rpcError(id, -32002, "Initialize the MCP session first")
	case method == "tools/list":
		if params["cursor"] != nil {
			return rpcError(id, -32602, "Unrecognized cursor")
		}
		result = map[string]any{"tools": agentTools}
	case method == "tools/call":
		name, _ := params["name"].(string)
		var tool map[string]any
		for _, t := range agentTools {
			if t["name"] == name {
				tool = t
			}
		}
		if tool == nil {
			return rpcError(id, -32602, "Unknown vbear tool")
		}
		args, err := checkAgentArgs(tool, params["arguments"])
		var value map[string]any
		if err == nil {
			value, err = s.l.AgentDispatch(name, args)
		}
		if err != nil {
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true}
			break
		}
		text, _ := json.Marshal(value)
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}}
		if s.version >= "2025-06-18" {
			result["structuredContent"] = value
		}
	default:
		return rpcError(id, -32601, "Method not found")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

// ServeAgentMCP serves the read-only harness tools over newline-delimited stdio.
func (l Library) ServeAgentMCP(in io.Reader, out io.Writer) error {
	session := &agentSession{l: l}
	reader := bufio.NewReaderSize(in, maxMCPLine+1)
	writer := bufio.NewWriter(out)
	for {
		line, err := reader.ReadSlice('\n')
		var reply map[string]any
		if errors.Is(err, bufio.ErrBufferFull) {
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = reader.ReadSlice('\n')
			}
			reply = rpcError(nil, -32700, "MCP message exceeds line size limit")
		} else if len(strings.TrimSpace(string(line))) == 0 {
			if err != nil {
				return nil
			}
			continue
		} else {
			var request map[string]any
			decoder := json.NewDecoder(strings.NewReader(string(line)))
			decoder.UseNumber()
			if jerr := decoder.Decode(&request); jerr != nil {
				reply = rpcError(nil, -32700, "Invalid JSON")
			} else {
				reply = session.respond(request)
			}
		}
		if reply != nil {
			data, _ := json.Marshal(reply)
			if _, werr := writer.Write(append(data, '\n')); werr != nil {
				return nil
			}
			if werr := writer.Flush(); werr != nil {
				return nil
			}
		}
		if err != nil {
			return nil
		}
	}
}
