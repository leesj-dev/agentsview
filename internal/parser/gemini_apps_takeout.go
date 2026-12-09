package parser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"
)

type GeminiAppsParseSummary struct{ Skipped, Errors int }

// GeminiAppsAttachmentResolver archives an attachment from the supplied export directories
// and returns its asset reference, or an empty string to retain its filename.
type GeminiAppsAttachmentResolver func(ctx context.Context, dirs []string, name string) string

type GeminiAppsExportParser interface {
	ParseGeminiAppsExport(context.Context, string, GeminiAppsAttachmentResolver, func(ParseResult) error) (GeminiAppsParseSummary, error)
}

func (p *geminiAppsImportOnlyProvider) ParseGeminiAppsExport(ctx context.Context, root string, resolve GeminiAppsAttachmentResolver, callback func(ParseResult) error) (GeminiAppsParseSummary, error) {
	jsonPaths, assetDirs, err := geminiAppsExportPaths(ctx, root)
	if err != nil {
		return GeminiAppsParseSummary{}, err
	}
	if len(jsonPaths) == 0 {
		return GeminiAppsParseSummary{}, errors.New("Gemini Apps Takeout requires MyActivity.json; HTML exports are not supported") //nolint:staticcheck // ST1005: Preserve the product name in the import error.
	}
	summary, admitted, err := parseGeminiAppsJSON(ctx, jsonPaths, assetDirs, resolve, callback)
	if err != nil {
		return summary, err
	}
	if !admitted {
		return summary, errors.New("input does not contain Gemini Apps My Activity JSON records")
	}
	return summary, nil
}

// geminiAppsPromptID distinguishes prompts with the same timestamp.
func geminiAppsPromptID(ts time.Time, occurrences map[string]int) string {
	key := ts.UTC().Format(time.RFC3339Nano)
	occurrence := occurrences[key]
	occurrences[key] = occurrence + 1
	hash := sha256.Sum256([]byte(key + "\x00" + strconv.Itoa(occurrence)))
	return hex.EncodeToString(hash[:])
}

func geminiAppsRender(nodes []*html.Node) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(geminiAppsVisibleTextInContext(n, false))
	}
	return b.String()
}

func normalizeGeminiAppsContentText(value string) string {
	const start, end = "\ue000", "\ue001"
	value = normalizeGeminiAppsVisibleTextWithMarkers(value)
	value = strings.TrimLeft(value, "\n")
	value = strings.TrimRight(value, "\n")
	return strings.NewReplacer(start, "", end, "").Replace(value)
}

func normalizeGeminiAppsVisibleTextWithMarkers(value string) string {
	const start, end = "\ue000", "\ue001"
	clean := func(part string) string {
		var out []rune
		pendingSpace := false
		for _, r := range part {
			if r == '\n' {
				for len(out) > 0 && out[len(out)-1] == ' ' {
					out = out[:len(out)-1]
				}
				out = append(out, '\n')
				pendingSpace = false
				continue
			}
			if unicode.IsSpace(r) {
				pendingSpace = true
				continue
			}
			if pendingSpace && len(out) > 0 && out[len(out)-1] != '\n' {
				out = append(out, ' ')
			}
			out = append(out, r)
			pendingSpace = false
		}
		for len(out) > 0 && out[len(out)-1] == ' ' {
			out = out[:len(out)-1]
		}
		for i := 0; i+2 < len(out); i++ {
			if out[i] == '\n' && out[i+1] == '\n' && out[i+2] == '\n' {
				out = append(out[:i+2], out[i+3:]...)
				i--
			}
		}
		return string(out)
	}
	var b strings.Builder
	for value != "" {
		startIndex := strings.Index(value, start)
		if startIndex < 0 {
			b.WriteString(clean(value))
			break
		}
		b.WriteString(clean(value[:startIndex]))
		value = value[startIndex+len(start):]
		endIndex := strings.Index(value, end)
		if endIndex < 0 {
			b.WriteString(value)
			break
		}
		// Keep the markers so callers trim only generated block newlines,
		// not newlines authored at the edges of preformatted text.
		b.WriteString(start + value[:endIndex] + end)
		value = value[endIndex+len(end):]
	}
	return b.String()
}

func geminiAppsVisibleTextInContext(n *html.Node, preserved bool) string {
	if n.Type == html.TextNode {
		return geminiAppsTextValue(n.Data, preserved)
	}
	if n.Type != html.ElementNode {
		return ""
	}
	tag := strings.ToLower(n.Data)
	if isGeminiAppsIgnored(tag) {
		return ""
	}
	preserved = preserved || tag == "pre"
	var b strings.Builder
	switch tag {
	case "br":
		b.WriteByte('\n')
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre", "li", "tr", "th", "td", "table", "ul", "ol":
		b.WriteByte('\n')
	}
	if tag == "pre" {
		b.WriteString("\ue000")
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		b.WriteString(geminiAppsVisibleTextInContext(child, preserved))
	}
	if tag == "pre" {
		b.WriteString("\ue001")
	}
	switch tag {
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre", "li", "tr", "th", "td", "table", "ul", "ol":
		b.WriteByte('\n')
	}
	if preserved {
		return strings.ReplaceAll(b.String(), "\r\n", "\n")
	}
	return b.String()
}

func geminiAppsTextValue(value string, preserved bool) string {
	value = sanitizeGeminiAppsText(value)
	if preserved {
		return strings.ReplaceAll(value, "\r\n", "\n")
	}
	if value == "" {
		return ""
	}
	if strings.TrimSpace(value) == "" {
		return " "
	}
	leading, trailing := unicode.IsSpace([]rune(value)[0]), unicode.IsSpace([]rune(value)[len([]rune(value))-1])
	value = strings.Join(strings.Fields(value), " ")
	if leading && value != "" {
		value = " " + value
	}
	if trailing && value != "" {
		value += " "
	}
	return value
}

func sanitizeGeminiAppsText(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r == 0 || r == 0x1b || r == 0x7f || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') || (r >= 0x80 && r <= 0x9f) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isGeminiAppsIgnored(tag string) bool {
	switch tag {
	case "script", "style", "template", "noscript":
		return true
	}
	return false
}

func geminiAppsExportPaths(ctx context.Context, root string) (jsonPaths, assetDirs []string, err error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, nil, fmt.Errorf("stat import source: %w", err)
	}
	if !info.IsDir() {
		if strings.EqualFold(filepath.Ext(root), ".json") {
			return []string{root}, []string{filepath.Dir(root)}, nil
		}
		return nil, nil, nil
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if strings.EqualFold(entry.Name(), "Gemini Apps") {
				assetDirs = append(assetDirs, filepath.Clean(path))
			}
			return nil
		}
		if strings.EqualFold(entry.Name(), "MyActivity.json") {
			dir := filepath.Dir(path)
			if dir == filepath.Clean(root) || strings.EqualFold(filepath.Base(dir), "Gemini Apps") {
				jsonPaths = append(jsonPaths, path)
				assetDirs = append(assetDirs, dir)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("walking import source: %w", err)
	}
	slices.Sort(jsonPaths)
	slices.Sort(assetDirs)
	return jsonPaths, slices.Compact(assetDirs), nil
}
