package parser

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type geminiAppsParse struct {
	results []ParseResult
	summary GeminiAppsParseSummary
	err     error
}

func parseGeminiAppsRoot(t *testing.T, root string) geminiAppsParse {
	t.Helper()
	var got geminiAppsParse
	provider, ok := NewProvider(AgentGeminiApps, ProviderConfig{})
	require.True(t, ok)
	exporter, ok := provider.(GeminiAppsExportParser)
	require.True(t, ok)
	got.summary, got.err = exporter.ParseGeminiAppsExport(t.Context(), root, nil, func(result ParseResult) error {
		got.results = append(got.results, result)
		return nil
	})
	return got
}

func geminiAppsMessageContents(result ParseResult) []string {
	contents := make([]string, 0, len(result.Messages))
	for _, message := range result.Messages {
		contents = append(contents, message.Content)
	}
	return contents
}

func geminiAppsHTMLFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "gemini-apps", "MyActivity.html"))
	require.NoError(t, err)
	return data
}

func TestParseGeminiAppsJSONGroupsTurnsAndPrefersJSON(t *testing.T) {
	root := t.TempDir()
	activityDir := filepath.Join(root, "Takeout", "My Activity", "Gemini Apps")
	require.NoError(t, os.MkdirAll(activityDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(activityDir, "MyActivity.json"), []byte(`[
	  {
	    "header":"Gemini Apps","title":"Prompted 다시 설명해 줘",
	    "time":"2026-01-05T12:00:00.485Z",
	    "details":[{"url":"https://gemini.google.com/app/0123456789abcdef"},{"url":"https://gemini.google.com/app/abcdef0123456789"}],
	    "safeHtmlItem":[{"html":"<p>첫 번째 답변 &amp; 예시</p>"},{"html":"<pre>  second draft\n</pre>"},{"html":"<script>hidden</script>"}]
	  },
	  {
	    "header":"Gemini Apps","title":"Gave feedback","time":"2026-01-05T10:00:00Z"
	  },
	  {
	    "header":"Gemini Apps","title":"Prompted Standalone","time":"2026-01-04T12:00:00.123Z",
	    "details":[{"url":"https://example.invalid/app/0123456789abcdef"}]
	  },
	  {
	    "header":"Gemini Apps","title":"Prompted ","time":"2026-01-04T12:00:00.123Z",
	    "subtitles":[{"name":"Do not use this label as a prompt"}],
	    "attachedFiles":["notes.txt","diagram.png"],"imageFile":"diagram.png"
	  },
	  {
	    "header":"Gemini Apps","title":"Prompted Review this",
	    "time":"2026-01-03T12:00:00.001Z",
	    "details":[{"name":"https://gemini.google.com/app/0123456789abcdef"}],
	    "subtitles":[{"name":"Review this.pdf","url":"Review%20this.pdf"},{"name":"Review this file\nKeep it brief."}],
	    "attachedFiles":["Review this.pdf"],"imageFile":"preview.png",
	    "safeHtmlItem":[{"html":"<p>Summary with <code>code</code>.</p>"}]
	  },
	  {
	    "header":"Gemini Apps","title":"Prompted Invalid timestamp","time":"yesterday"
	  },
	  {
	    "header":"Search","title":"Prompted Other product","time":"2026-01-01T11:00:00Z"
	  }
	]`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(activityDir, "MyActivity.html"), geminiAppsHTMLFixture(t), 0o644))

	got := parseGeminiAppsRoot(t, root)
	require.NoError(t, got.err)
	assert.Equal(t, GeminiAppsParseSummary{Skipped: 1, Errors: 1}, got.summary)
	require.Len(t, got.results, 3)

	chat := got.results[0]
	const firstPrompt = "Review this file\nKeep it brief."
	assert.Equal(t, "gemini-apps:takeout:0123456789abcdef", chat.Session.ID)
	assert.Equal(t, AgentGeminiApps, chat.Session.Agent)
	assert.Equal(t, "gemini.google.com", chat.Session.Project)
	assert.Equal(t, firstPrompt, chat.Session.FirstMessage)
	assert.Equal(t, firstPrompt, chat.Session.SessionName)
	assert.Equal(t, 5, chat.Session.MessageCount)
	assert.Equal(t, 2, chat.Session.UserMessageCount)
	assert.Equal(t, "2026-01-03T12:00:00.001Z", chat.Session.StartedAt.Format(time.RFC3339Nano))
	assert.Equal(t, "2026-01-05T12:00:00.485Z", chat.Session.EndedAt.Format(time.RFC3339Nano))
	assert.Equal(t, []string{firstPrompt + "\nAttachment: Review this.pdf\nAttachment: preview.png", "Summary with code.", "다시 설명해 줘", "첫 번째 답변 & 예시", "  second draft\n"},
		geminiAppsMessageContents(chat))
	var roles []RoleType
	var ordinals []int
	for _, msg := range chat.Messages {
		roles = append(roles, msg.Role)
		ordinals = append(ordinals, msg.Ordinal)
	}
	assert.Equal(t, []RoleType{RoleUser, RoleAssistant, RoleUser, RoleAssistant, RoleAssistant}, roles)
	assert.Equal(t, []int{0, 1, 2, 3, 4}, ordinals)
	assert.Equal(t, []string{"Standalone"}, geminiAppsMessageContents(got.results[1]))
	assert.Equal(t, []string{"Attachment: notes.txt\nAttachment: diagram.png"}, geminiAppsMessageContents(got.results[2]))
	assert.Equal(t, "Attachment: notes.txt", got.results[2].Session.FirstMessage)
	assert.Equal(t, "Attachment: notes.txt", got.results[2].Session.SessionName)
	assert.NotEqual(t, got.results[1].Session.ID, got.results[2].Session.ID)

	direct := parseGeminiAppsRoot(t, filepath.Join(activityDir, "MyActivity.json"))
	require.NoError(t, direct.err)
	assert.Equal(t, got.results, direct.results)
}

func TestParseGeminiAppsMalformedJSONDoesNotImportHTML(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "MyActivity.json"), []byte(`[
	  {"header":"Gemini Apps","title":"Prompted Valid","time":"2026-01-05T12:00:00Z"},
	`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "MyActivity.html"), geminiAppsHTMLFixture(t), 0o644))

	got := parseGeminiAppsRoot(t, root)
	require.ErrorContains(t, got.err, "parsing Takeout JSON")
	assert.Empty(t, got.results)
}

func TestParseGeminiAppsRejectsHTMLExport(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.html")
	require.NoError(t, os.WriteFile(path, geminiAppsHTMLFixture(t), 0o644))
	got := parseGeminiAppsRoot(t, path)
	require.ErrorContains(t, got.err, "HTML exports are not supported")
	assert.Empty(t, got.results)
}

func TestParseGeminiAppsResponseRenderingIsPlainText(t *testing.T) {
	tests := []struct {
		name     string
		response string
		want     string
	}{
		{name: "inline separator", response: `<span>left</span> <strong>right</strong>`, want: "left right"},
		{name: "duplicate boundary space", response: `<span>left </span> <strong>right</strong>`, want: "left right"},
		{name: "link", response: `<p>See <a href="https://example.invalid">source</a> for details</p>`, want: "See source for details"},
		{name: "nested inline", response: `<p>Read <span><strong>this</strong></span> now</p>`, want: "Read this now"},
		{name: "list", response: `<ul><li>first <a href="https://example.invalid">link</a></li><li><span>second</span> item</li></ul>`, want: "first link\n\nsecond item"},
		{name: "heading quote table", response: `<h2>Heading</h2><blockquote>quote</blockquote><table><tr><th>key</th><td>value</td></tr></table>`, want: "Heading\n\nquote\n\nkey\n\nvalue"},
		{name: "br inside paragraph", response: `<p>line one<br>line two</p><p>next</p>`, want: "line one\nline two\n\nnext"},
		{name: "inline code", response: `<p>Use <code>go test</code> now</p>`, want: "Use go test now"},
		{name: "nested code collapses spaces", response: `<span><code>  x  y  </code></span>`, want: "x y"},
		{
			name:     "preformatted code keeps authored whitespace",
			response: "<p>intro</p><pre><code>  line one\n\tline  two  \n`one` and ```three```  \n</code></pre><p>inline <code>  x  </code></p>",
			want:     "intro\n\n  line one\n\tline  two  \n`one` and ```three```  \n\n\ninline x",
		},
		{name: "boundary preformatted whitespace", response: "<pre><code>  leading\n\tbody\n  </code></pre>", want: "  leading\n\tbody\n  "},
		{name: "boundary preformatted newlines", response: "<pre><code>\nbody\n</code></pre>", want: "\nbody\n"},
		{
			name:     "hidden elements and comments",
			response: "\n<!-- generated marker -->\n<script>secret script</script><style>secret style</style><template><p>secret template</p></template><noscript>secret noscript</noscript>\n<p>answer</p>\n",
			want:     "answer",
		},
		{name: "empty formatting nodes", response: `<p>one</p><strong></strong><span></span><p></p><code></code><p>two</p>`, want: "one\n\ntwo"},
		{name: "entities", response: `<p><strong>first</strong> answer &amp; detail</p>`, want: "first answer & detail"},
		{name: "control characters", response: "<p>first\x7f\u0085\u009b answer</p>", want: "first answer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "MyActivity.json")
			reply, err := json.Marshal(tt.response)
			require.NoError(t, err)
			fixture := fmt.Sprintf(`[{"header":"Gemini Apps","title":"Prompted Example","time":"2025-01-02T15:04:05Z",
				"safeHtmlItem":[{"html":%s}]}]`, reply)
			require.NoError(t, os.WriteFile(path, []byte(fixture), 0o644))
			got := parseGeminiAppsRoot(t, path)
			require.NoError(t, got.err)
			require.Len(t, got.results, 1)
			require.Len(t, got.results[0].Messages, 2)
			assert.Equal(t, tt.want, got.results[0].Messages[1].Content)
		})
	}
}
