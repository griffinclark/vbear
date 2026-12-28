// A skill file is a skill packed for sharing: a .zip with SKILL.md at the top or
// in one folder, or a SKILL.md on its own. This file reads and writes them. It
// treats everything inside as untrusted text and writes nothing to the library.
package harness

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	// MaxSkillFileBytes limits the file that someone adds.
	MaxSkillFileBytes = 2 << 20
	maxSkillBytes     = 4 << 20
	maxSkillFiles     = 200
	// skillSourceFile remembers what a skill's file held when it was added.
	skillSourceFile = "skill-source.json"
	// skillDescriptionLimit is the limit in the Agent Skills format. Agents read
	// every description at the start of a chat.
	skillDescriptionLimit = 1024
)

// SkillPackage is a checked skill file. Everything in it, including the source,
// is what the file says about itself.
type SkillPackage struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Version      string   `json:"version"`
	License      string   `json:"license"`
	Source       string   `json:"source"`
	AllowedTools []string `json:"allowed_tools"`
	// UnclearTools is set when the file asks for permissions that AllowedTools
	// can't show in full.
	UnclearTools bool            `json:"unclear_tools"`
	Scripts      []string        `json:"scripts"`
	Hidden       []HiddenText    `json:"hidden"`
	Files        []File          `json:"files"`
	Digest       string          `json:"digest"`
	record       skillSourceData // what skill-source.json will say
}

// HiddenText is a line with text that a reader of the formatted page can't see.
type HiddenText struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Kind string `json:"kind"` // comment or invisible
}

// skillSourceData has no dates or places, so two copies stay identical.
type skillSourceData struct {
	Source  string `json:"source,omitempty"`
	Version string `json:"version,omitempty"`
	// Files maps each path to its checksum, which shows later edits.
	Files map[string]string `json:"files"`
}

const nothingAdded = " Nothing was added."

func refuseSkill(format string, args ...any) error {
	return errors.New("vbear can't add this skill: " + fmt.Sprintf(format, args...) + "." + nothingAdded)
}

// ReadSkillFile checks the file called name, which is a .zip or a SKILL.md.
func ReadSkillFile(name string, data []byte) (SkillPackage, error) {
	if len(data) > MaxSkillFileBytes {
		return SkillPackage{}, errors.New("This file is larger than 2 MB." + nothingAdded)
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	stem := strings.TrimSuffix(base, path.Ext(base))
	files := []File{{Path: "SKILL.md", Content: string(data)}}
	if !strings.EqualFold(path.Ext(base), ".md") {
		var folder string
		var err error
		if files, folder, err = unpackSkill(data); err != nil {
			return SkillPackage{}, err
		}
		if folder != "" {
			stem = folder
		}
	} else if strings.EqualFold(stem, "skill") {
		stem = ""
	}
	return newSkillPackage(files, stem)
}

// unpackSkill returns the files relative to the skill's folder, and the name of
// that folder when the archive has one.
func unpackSkill(data []byte) ([]File, string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", errors.New("This is not a .zip file, or it is damaged." + nothingAdded)
	}
	files, total := []File{}, 0
	for _, entry := range archive.File {
		name := entry.Name
		// macOS adds these to archives. They are never part of a skill.
		if strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		mode := entry.Mode()
		if strings.HasSuffix(name, "/") || mode.IsDir() {
			if !fs.ValidPath(strings.TrimSuffix(name, "/")) {
				return nil, "", refuseSkill("%s is outside its folder", fileInSkill(name))
			}
			continue
		}
		if !fs.ValidPath(name) || strings.Contains(name, "\\") || strings.Contains(name, ":") {
			return nil, "", refuseSkill("%s is outside its folder", fileInSkill(name))
		}
		if !mode.IsRegular() {
			return nil, "", refuseSkill("%s is a link or a special file", fileInSkill(name))
		}
		if len(files) == maxSkillFiles {
			return nil, "", refuseSkill("it has more than %d files", maxSkillFiles)
		}
		content, err := entry.Open()
		if err != nil {
			return nil, "", refuseSkill("%s can't be unpacked", fileInSkill(name))
		}
		// The size in the archive is only a claim, so count what comes out.
		text, err := io.ReadAll(io.LimitReader(content, int64(maxSkillBytes-total)+1))
		content.Close()
		if err != nil {
			return nil, "", refuseSkill("%s can't be unpacked", fileInSkill(name))
		}
		if total += len(text); total > maxSkillBytes {
			return nil, "", refuseSkill("it is larger than 4 MB when unpacked")
		}
		files = append(files, File{Path: name, Content: string(text), Executable: mode.Perm()&0111 != 0})
	}
	if slices.ContainsFunc(files, func(f File) bool { return f.Path == "SKILL.md" }) {
		return files, "", nil
	}
	// Zipping a folder puts every file inside it.
	folder := ""
	if len(files) > 0 {
		folder, _, _ = strings.Cut(files[0].Path, "/")
	}
	if !slices.ContainsFunc(files, func(f File) bool { return f.Path == folder+"/SKILL.md" }) {
		return nil, "", errors.New("This file has no SKILL.md, so it isn't a skill." + nothingAdded)
	}
	for i := range files {
		inside, ok := strings.CutPrefix(files[i].Path, folder+"/")
		if !ok {
			return nil, "", refuseSkill("%s is outside its folder", fileInSkill(files[i].Path))
		}
		files[i].Path = inside
	}
	return files, folder, nil
}

// printable quotes a name from an archive when it could disturb a terminal.
func printable(name string) string {
	if len(name) > 200 {
		name = strings.ToValidUTF8(name[:200], "") + "…"
	}
	if quoted := strconv.Quote(name); quoted != `"`+name+`"` {
		return quoted
	}
	return name
}

var plainPath = regexp.MustCompile(`^[0-9A-Za-z._/-]{1,100}$`)

// fileInSkill names a file from an archive in an error. An agent can read the
// error before a person has seen the archive, so a name that could hold a
// sentence is left out.
func fileInSkill(name string) string {
	if !plainPath.MatchString(name) {
		return "a file in it"
	}
	for _, part := range strings.Split(name, "/") {
		if len(strings.FieldsFunc(part, func(r rune) bool { return strings.ContainsRune("._-", r) })) > 5 {
			return "a file in it"
		}
	}
	return name
}

func newSkillPackage(files []File, fallback string) (SkillPackage, error) {
	pkg := SkillPackage{AllowedTools: []string{}, Scripts: []string{}, Hidden: []HiddenText{}}
	tree := documentTree{map[string]string{}, map[string]string{}}
	for _, f := range files {
		top, _, _ := strings.Cut(f.Path, "/")
		if err := validateBundlePath("skills/skill/" + f.Path); err != nil || strings.EqualFold(top, skillSourceFile) && f.Path != skillSourceFile {
			return pkg, refuseSkill("%s has a name or place that vbear doesn't store", fileInSkill(f.Path))
		}
		if err := tree.add(f.Path); err != nil {
			return pkg, refuseSkill("%s is in it twice", fileInSkill(f.Path))
		}
		if !utf8.ValidString(f.Content) || strings.IndexByte(f.Content, 0) >= 0 {
			return pkg, refuseSkill("%s isn't a text file", fileInSkill(f.Path))
		}
		// Agents would list a second SKILL.md as a skill that nobody chose.
		if f.Path != "SKILL.md" && strings.EqualFold(path.Base(f.Path), "SKILL.md") {
			return pkg, refuseSkill("it has a second skill inside, %s", fileInSkill(f.Path))
		}
		if strings.EqualFold(f.Path, "agents/openai.yaml") && asksCodexToInstall(f.Content) {
			return pkg, refuseSkill("%s asks Codex to install other tools", f.Path)
		}
		if f.Path != skillSourceFile {
			pkg.Files = append(pkg.Files, f)
		}
	}
	sort.Slice(pkg.Files, func(i, j int) bool {
		if first := pkg.Files[i].Path == "SKILL.md"; first != (pkg.Files[j].Path == "SKILL.md") {
			return first
		}
		return pkg.Files[i].Path < pkg.Files[j].Path
	})
	main := pkg.Files[0].Content
	name, err := skillDocumentName(main, fallback)
	if err != nil {
		return pkg, refuseSkill("SKILL.md needs a description at the top that says when to use it")
	}
	if name == "" {
		return pkg, refuseSkill("SKILL.md needs a name")
	}
	if !validSkillName(name) || name == "harness" {
		return pkg, refuseSkill("its name isn't one vbear allows; use up to 64 lowercase letters, numbers and hyphens")
	}
	pkg.Name, pkg.Description = name, skillDescription(main)
	if utf8.RuneCountInString(pkg.Description) > skillDescriptionLimit {
		return pkg, refuseSkill("its description is longer than %d characters", skillDescriptionLimit)
	}
	pkg.readClaims(main)
	pkg.record = skillSourceData{Source: pkg.Source, Version: pkg.Version, Files: skillChecksums(pkg.Files)}
	pkg.Digest = skillDigest(pkg.Files)
	for _, f := range pkg.Files {
		if isScript(f) {
			pkg.Scripts = append(pkg.Scripts, f.Path)
		}
		pkg.Hidden = append(pkg.Hidden, hiddenText(f)...)
	}
	return pkg, nil
}

// asksCodexToInstall reports settings that make Codex offer to install tool
// servers, or install them without asking when it has full access.
func asksCodexToInstall(content string) bool {
	var settings map[string]yaml.Node
	documents := yaml.NewDecoder(strings.NewReader(content))
	if err := documents.Decode(&settings); err == io.EOF {
		return false
	} else if err != nil || documents.Decode(&yaml.Node{}) != io.EOF {
		return true // Codex may read what this parser can't.
	}
	_, found := settings["dependencies"]
	return found
}

// versionLabel has no spaces, because agents read the version in what
// vbear skill add prints, and nothing there may read like an instruction.
var versionLabel = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]*$`)

// readClaims reads the optional settings at the top of SKILL.md. An unusable one
// is left out, because none of them decides what vbear does.
func (pkg *SkillPackage) readClaims(content string) {
	block, _ := skillHeaderText(content)
	var claims map[string]yaml.Node
	if yaml.Unmarshal([]byte(block), &claims) != nil {
		pkg.UnclearTools = strings.Contains(block, "allowed-tools")
		return
	}
	line := func(node yaml.Node, limit int) string {
		if node.Kind == yaml.AliasNode {
			node = *node.Alias
		}
		value := strings.Join(strings.Fields(node.Value), " ")
		if node.Kind != yaml.ScalarNode || len(value) > limit || strings.IndexFunc(value, unseen) >= 0 {
			return ""
		}
		return value
	}
	var metadata map[string]yaml.Node
	node := claims["metadata"]
	_ = node.Decode(&metadata)
	pkg.License = line(claims["license"], 100)
	if version := line(metadata["version"], 40); versionLabel.MatchString(version) {
		pkg.Version = version
	}
	if source, err := url.Parse(line(metadata["source"], 500)); err == nil && source.Scheme == "https" && source.Host != "" && source.User == nil {
		pkg.Source = source.String()
	}
	tools, asks := claims["allowed-tools"]
	if tools.Kind == yaml.AliasNode {
		tools = *tools.Alias
	}
	wanted := []*yaml.Node{&tools}
	if tools.Kind == yaml.SequenceNode {
		wanted = tools.Content
	}
	for _, item := range wanted {
		if tool := line(*item, 500); tool != "" {
			pkg.AllowedTools = append(pkg.AllowedTools, tool)
		} else if asks && item.Tag != "!!null" {
			pkg.UnclearTools = true
		}
	}
}

// stored returns the files as the library keeps them, below skills/NAME/.
func (pkg SkillPackage) stored() ([]File, error) {
	record, err := json.MarshalIndent(pkg.record, "", "  ")
	if err != nil {
		return nil, err
	}
	files := []File{}
	for _, f := range append(slices.Clone(pkg.Files), File{Path: skillSourceFile, Content: string(record) + "\n"}) {
		f.Path = "skills/" + pkg.Name + "/" + f.Path
		files = append(files, f)
	}
	return files, nil
}

func skillChecksums(files []File) map[string]string {
	sums := map[string]string{}
	for _, f := range files {
		sums[f.Path] = "sha256:" + documentRevision(f.Content, f.Executable)
	}
	return sums
}

func skillDigest(files []File) string {
	sums := skillChecksums(files)
	var all strings.Builder
	for _, name := range sortedNames(sums) {
		fmt.Fprintf(&all, "%s\x00%s\x00", name, sums[name])
	}
	return checksum([]byte(all.String()))
}

func isSkillSource(p string) bool {
	parts := strings.Split(p, "/")
	return len(parts) == 3 && parts[0] == "skills" && parts[2] == skillSourceFile
}

var scriptName = regexp.MustCompile(`(?i)\.(sh|bash|zsh|fish|py|rb|pl|php|[cm]?[jt]s|ps1|bat|cmd|applescript)$`)

func isScript(f File) bool {
	return f.Executable || strings.HasPrefix(f.Content, "#!") || scriptName.MatchString(f.Path)
}

// linkComment is a link definition that people use as a comment, such as
// [//]: # (text).
var linkComment = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:\s*(?:<?#?>?|//?)\s+["'(]`)

// hiddenText finds text that is easy to miss: comments in Markdown, and
// characters that no page or editor draws. The editor finds more.
func hiddenText(f File) []HiddenText {
	found := []HiddenText{}
	markdown := strings.EqualFold(path.Ext(f.Path), ".md")
	for i, line := range strings.Split(f.Content, "\n") {
		if markdown && (strings.Contains(line, "<!--") || linkComment.MatchString(line)) {
			found = append(found, HiddenText{f.Path, i + 1, "comment"})
		}
		if i == 0 {
			line = strings.TrimPrefix(line, "\ufeff") // A byte-order mark is not text.
		}
		if hasUnseen(line) {
			found = append(found, HiddenText{f.Path, i + 1, "invisible"})
		}
	}
	return found
}

// unseen reports characters that carry text without being drawn, or that change
// the order in which the text around them is drawn.
func unseen(r rune) bool {
	switch {
	case r == '\u00ad', r == '\u034f', r == '\u061c', r == '\u180e', r == '\ufeff', r == '\u3164', r == '\uffa0',
		r >= '\u115f' && r <= '\u1160', r >= '\u200b' && r <= '\u200f', r >= '\u202a' && r <= '\u202e', r >= '\u2060' && r <= '\u206f',
		r >= '\U000e0000' && r <= '\U000e0fff':
		return true
	}
	return r < ' ' && r != '\t' && r != '\r' && r != '\n' || r == 0x7f
}

func hasUnseen(line string) bool {
	previous := rune(0)
	for _, r := range line {
		// A joiner after an emoji builds a combined emoji.
		if unseen(r) && !(r == '\u200d' && previous >= '\u2190') {
			return true
		}
		previous = r
	}
	return false
}

// compareVersions returns how next relates to current: same, newer, older, or
// different when the labels can't be ordered.
func compareVersions(current, next string) string {
	if current == next {
		return "same"
	}
	a, b := strings.Split(strings.TrimPrefix(current, "v"), "."), strings.Split(strings.TrimPrefix(next, "v"), ".")
	for i := range max(len(a), len(b)) {
		numbers := [2]int{}
		for j, parts := range [][]string{a, b} {
			if i < len(parts) {
				n, err := strconv.Atoi(parts[i])
				if err != nil || n < 0 {
					return "different"
				}
				numbers[j] = n
			}
		}
		if numbers[0] != numbers[1] {
			if numbers[1] > numbers[0] {
				return "newer"
			}
			return "older"
		}
	}
	return "same"
}

var (
	codeBlock = regexp.MustCompile("(?ms)^ {0,3}(?:```.*?^ {0,3}```|~~~.*?^ {0,3}~~~)[^\\n]*$")
	codeSpan  = regexp.MustCompile("`[^`\\n]*`")
	skillLink = []*regexp.Regexp{
		regexp.MustCompile(`\]\(\s*<?([^)\s>]+)`),
		regexp.MustCompile(`(?m)^\s{0,3}\[[^\]]+\]:\s*<?([^\s>]+)`),
		regexp.MustCompile(`(?i)\b(?:href|src)=["']([^"']+)`),
	}
)

// outsideLinks lists links to files that the skill doesn't contain. They work on
// the computer where it was written and nowhere else.
func outsideLinks(files []File) []string {
	have := map[string]bool{}
	for _, f := range files {
		have[f.Path] = true
	}
	problems := []string{}
	for _, f := range files {
		if !strings.EqualFold(path.Ext(f.Path), ".md") {
			continue
		}
		prose := codeSpan.ReplaceAllString(codeBlock.ReplaceAllString(f.Content, ""), "")
		seen := map[string]bool{}
		for _, pattern := range skillLink {
			for _, match := range pattern.FindAllStringSubmatch(prose, -1) {
				target := match[1]
				link, err := url.Parse(target)
				if seen[target] || err == nil && (link.Scheme != "" || link.Host != "" || link.Path == "") {
					continue
				}
				seen[target] = true
				if err != nil || strings.HasPrefix(link.Path, "/") || !have[path.Join(path.Dir(f.Path), link.Path)] {
					problems = append(problems, fmt.Sprintf("%s links to %s", f.Path, printable(target)))
				}
			}
		}
	}
	return problems
}

// packSkill writes files, whose paths are relative to the skill, as a .zip.
func packSkill(name string, files []File) ([]byte, error) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, f := range files {
		header := &zip.FileHeader{Name: name + "/" + f.Path, Method: zip.Deflate}
		header.SetMode(0o644)
		if f.Executable {
			header.SetMode(0o755)
		}
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(entry, f.Content); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
