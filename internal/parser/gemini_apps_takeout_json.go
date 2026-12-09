package parser

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"go.kenn.io/agentsview/internal/ctxio"
)

type geminiAppsJSONEntry struct {
	Header        string   `json:"header"`
	Time          string   `json:"time"`
	Title         string   `json:"title"`
	AttachedFiles []string `json:"attachedFiles"`
	ImageFile     string   `json:"imageFile"`
	Details       []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"details"`
	Subtitles []struct {
		Name string `json:"name"`
	} `json:"subtitles"`
	Responses []struct {
		HTML string `json:"html"`
	} `json:"safeHtmlItem"`
}

type geminiAppsJSONTurn struct {
	time      time.Time
	prompt    string
	responses []string
	files     []string
}

var geminiAppsConversationURL = regexp.MustCompile(`^https://gemini\.google\.com/app/([0-9a-f]+)$`)

// parseGeminiAppsJSON validates the input files before emitting sessions. The
// Takeout namespace keeps these transcripts independent of Chrome Sync, whose
// representation can contain a different set of turns and reply drafts.
func parseGeminiAppsJSON(ctx context.Context, paths, assetDirs []string, resolve GeminiAppsAttachmentResolver, callback func(ParseResult) error) (summary GeminiAppsParseSummary, admitted bool, err error) {
	groups := make(map[string][]geminiAppsJSONTurn)
	var ids []string
	occurrences := make(map[string]int)
	for _, path := range paths {
		entries, err := readGeminiAppsJSON(ctx, path)
		if err != nil {
			return summary, admitted, err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return summary, admitted, err
			}
			if entry.Header != "Gemini Apps" {
				continue
			}
			admitted = true
			titlePrompt, prompted := strings.CutPrefix(entry.Title, "Prompted ")
			if !prompted {
				summary.Skipped++
				continue
			}
			turn, err := entry.turn(titlePrompt)
			if err != nil {
				summary.Errors++
				continue
			}
			id := entry.conversationID()
			if id == "" {
				id = "prompt:" + geminiAppsPromptID(turn.time, occurrences)
			}
			id = "gemini-apps:takeout:" + id
			if _, exists := groups[id]; !exists {
				ids = append(ids, id)
			}
			groups[id] = append(groups[id], turn)
		}
	}
	if admitted && len(ids) == 0 {
		return summary, admitted, errors.New("input contains no admissible Prompted records")
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return summary, admitted, err
		}
		result := geminiAppsJSONSession(ctx, id, groups[id], assetDirs, resolve)
		if err := ctx.Err(); err != nil {
			return summary, admitted, err
		}
		if err := callback(result); err != nil {
			return summary, admitted, err
		}
	}
	return summary, admitted, nil
}

func readGeminiAppsJSON(ctx context.Context, path string) ([]geminiAppsJSONEntry, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading Takeout JSON: %w", err)
	}
	defer file.Close()
	var entries []geminiAppsJSONEntry
	if err := json.UnmarshalRead(ctxio.Reader{Context: ctx, Reader: file}, &entries); err != nil {
		return nil, fmt.Errorf("parsing Takeout JSON: %w", err)
	}
	return entries, nil
}

func (entry geminiAppsJSONEntry) turn(titlePrompt string) (geminiAppsJSONTurn, error) {
	ts, err := time.Parse(time.RFC3339, entry.Time)
	if err != nil {
		return geminiAppsJSONTurn{}, err
	}

	prefix := strings.TrimSpace(sanitizeGeminiAppsText(titlePrompt))
	prompt := prefix
	if prefix != "" {
		for _, subtitle := range entry.Subtitles {
			fullText := strings.TrimSpace(sanitizeGeminiAppsText(subtitle.Name))
			if len(fullText) > len(prompt) && strings.HasPrefix(fullText, prefix) &&
				!slices.Contains(entry.AttachedFiles, fullText) && fullText != entry.ImageFile {
				prompt = fullText
			}
		}
	}

	files := slices.Clone(entry.AttachedFiles)
	if entry.ImageFile != "" && !slices.Contains(files, entry.ImageFile) {
		files = append(files, entry.ImageFile)
	}
	if prompt == "" && len(files) == 0 {
		return geminiAppsJSONTurn{}, errors.New("prompted activity record has no prompt or attachments")
	}

	turn := geminiAppsJSONTurn{time: ts.UTC(), prompt: prompt, files: files}
	for _, response := range entry.Responses {
		nodes, err := html.ParseFragment(strings.NewReader(response.HTML),
			&html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"})
		if err != nil {
			return geminiAppsJSONTurn{}, err
		}
		if text := normalizeGeminiAppsContentText(geminiAppsRender(nodes)); text != "" {
			turn.responses = append(turn.responses, text)
		}
	}
	return turn, nil
}

func (entry geminiAppsJSONEntry) conversationID() string {
	for _, detail := range entry.Details {
		for _, link := range []string{detail.URL, detail.Name} {
			if match := geminiAppsConversationURL.FindStringSubmatch(link); match != nil {
				return match[1]
			}
		}
	}
	return ""
}

func (turn geminiAppsJSONTurn) userContent(ctx context.Context, assetDirs []string, resolve GeminiAppsAttachmentResolver) string {
	var content strings.Builder
	content.WriteString(turn.prompt)
	for _, file := range turn.files {
		if content.Len() > 0 {
			content.WriteByte('\n')
		}
		if resolve != nil {
			if ref := resolve(ctx, assetDirs, file); ref != "" {
				content.WriteString(assetImageMarkdown(ref))
				continue
			}
		}
		content.WriteString(geminiAppsAttachmentLabel(file))
	}
	return content.String()
}

func geminiAppsAttachmentLabel(name string) string {
	return "Attachment: " + sanitizeGeminiAppsText(name)
}

//nolint:nilaway // The caller records each ID when appending its first turn.
func geminiAppsJSONSession(ctx context.Context, id string, turns []geminiAppsJSONTurn, assetDirs []string, resolve GeminiAppsAttachmentResolver) ParseResult {
	slices.SortStableFunc(turns, func(a, b geminiAppsJSONTurn) int { return a.time.Compare(b.time) })
	var messages []ParsedMessage
	appendMessage := func(role RoleType, content string, ts time.Time) {
		messages = append(messages, ParsedMessage{
			Ordinal: len(messages), Role: role, Content: content, Timestamp: ts, ContentLength: len(content),
		})
	}
	for _, turn := range turns {
		appendMessage(RoleUser, turn.userContent(ctx, assetDirs, resolve), turn.time)
		for _, response := range turn.responses {
			appendMessage(RoleAssistant, response, turn.time)
		}
	}
	first, last := turns[0], turns[len(turns)-1]
	preview := first.prompt
	if preview == "" {
		preview = geminiAppsAttachmentLabel(first.files[0])
	}
	return ParseResult{
		Session: ParsedSession{
			ID: id, Project: "gemini.google.com", Machine: "local", Agent: AgentGeminiApps,
			FirstMessage: preview, SessionName: preview,
			StartedAt: first.time, EndedAt: last.time,
			MessageCount: len(messages), UserMessageCount: len(turns),
		},
		Messages: messages,
	}
}
