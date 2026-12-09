package importer

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/db"
)

const geminiFirstPrompt = `{"header":"Gemini Apps","title":"Prompted first prompt","time":"2025-01-02T15:04:05-04:00",
  "safeHtmlItem":[{"html":"<p>first answer</p>"}]}`

const geminiSecondPrompt = `{"header":"Gemini Apps","title":"Prompted second prompt","time":"2025-01-05T23:04:05Z",
  "safeHtmlItem":[{"html":"<p>second answer</p>"}]}`

const geminiActivityExport = "[" + geminiFirstPrompt + "," + geminiSecondPrompt + `,
  {"header":"Gemini Apps","title":"Created a canvas","time":"2025-01-03T23:04:05Z"},
  {"header":"Gemini Apps","title":"Gave feedback","time":"2025-01-04T23:04:05Z"},
  {"header":"Gemini Apps","title":"Unknown activity","time":"2025-01-06T23:04:05Z"}
]`

const geminiSinglePromptExport = "[" + geminiFirstPrompt + "]"

func TestImportGeminiApps(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.json")
	require.NoError(t, os.WriteFile(
		path, []byte(geminiActivityExport), 0o644,
	))

	d := testDB(t)
	stats, err := ImportGeminiApps(
		t.Context(), d, root, "", nil, "test-machine",
	)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Imported)
	assert.Equal(t, 0, stats.Updated)
	assert.Equal(t, 3, stats.Skipped)
	assert.Zero(t, stats.Errors)

	sessions, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	assert.Len(t, sessions.Sessions, 2)
	assert.Equal(t, "test-machine", sessions.Sessions[0].Machine)
}

func TestImportGeminiAppsReimportUpdatesResponseWithStableID(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.json")
	initial := geminiSinglePromptExport
	require.NoError(t, os.WriteFile(path, []byte(initial), 0o644))

	d := testDB(t)
	first, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 1, first.Imported)
	initialPage, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	require.Len(t, initialPage.Sessions, 1)
	initialID := initialPage.Sessions[0].ID

	updated := strings.ReplaceAll(initial, "first answer", "updated answer")
	require.NoError(t, os.WriteFile(path, []byte(updated), 0o644))
	second, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 0, second.Imported)
	assert.Equal(t, 1, second.Updated)
	assert.Zero(t, second.Skipped)

	page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	require.Len(t, page.Sessions, 1)
	assert.Equal(t, initialID, page.Sessions[0].ID)
	messages, err := d.GetAllMessages(t.Context(), page.Sessions[0].ID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, "first prompt", messages[0].Content)
	assert.Equal(t, "user", messages[0].Role)
	assert.Equal(t, "updated answer", messages[1].Content)
	assert.Equal(t, "assistant", messages[1].Role)
}

func geminiAppsSessionIDs(t *testing.T, d *db.DB) map[string]bool {
	t.Helper()
	page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	ids := make(map[string]bool, len(page.Sessions))
	for _, session := range page.Sessions {
		ids[session.ID] = true
	}
	return ids
}

func TestImportGeminiAppsReimportAfterPrependKeepsExistingSessions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.json")
	first, second := geminiFirstPrompt, geminiSecondPrompt
	prepended := `{"header":"Gemini Apps","title":"Prompted prepended","time":"2025-01-01T20:04:05Z"}`
	require.NoError(t, os.WriteFile(path, []byte("["+first+","+second+"]"), 0o644))

	d := testDB(t)
	initial, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 2, initial.Imported)
	initialIDs := geminiAppsSessionIDs(t, d)

	require.NoError(t, os.WriteFile(path, []byte("["+prepended+","+first+","+second+"]"), 0o644))
	secondImport, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 1, secondImport.Imported)
	assert.Zero(t, secondImport.Updated)
	assert.Equal(t, 2, secondImport.Skipped)
	assert.Zero(t, secondImport.Errors)

	page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	assert.Len(t, page.Sessions, 3)
	finalIDs := geminiAppsSessionIDs(t, d)
	for id := range initialIDs {
		assert.True(t, finalIDs[id])
	}
}

func TestImportGeminiAppsReimportAfterReorderKeepsExistingSessions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.json")
	first, second := geminiFirstPrompt, geminiSecondPrompt
	require.NoError(t, os.WriteFile(path, []byte("["+first+","+second+"]"), 0o644))

	d := testDB(t)
	initial, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 2, initial.Imported)
	initialIDs := geminiAppsSessionIDs(t, d)

	require.NoError(t, os.WriteFile(path, []byte("["+second+","+first+"]"), 0o644))
	reordered, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Zero(t, reordered.Imported)
	assert.Zero(t, reordered.Updated)
	assert.Equal(t, 2, reordered.Skipped)
	assert.Zero(t, reordered.Errors)

	page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	assert.Len(t, page.Sessions, 2)
	finalIDs := geminiAppsSessionIDs(t, d)
	for id := range initialIDs {
		assert.True(t, finalIDs[id])
	}
}

func TestImportGeminiAppsPersistsTimestampInUTC(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.json")
	require.NoError(t, os.WriteFile(path, []byte(geminiSinglePromptExport), 0o644))

	d := testDB(t)
	stats, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.Imported)

	page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	require.Len(t, page.Sessions, 1)
	stored, err := d.GetSessionFull(t.Context(), page.Sessions[0].ID)
	require.NoError(t, err)
	require.NotNil(t, stored.StartedAt)
	require.NotNil(t, stored.EndedAt)
	assert.Equal(t, "2025-01-02T19:04:05Z", *stored.StartedAt)
	assert.Equal(t, *stored.StartedAt, *stored.EndedAt)
	messages, err := d.GetAllMessages(t.Context(), page.Sessions[0].ID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, *stored.StartedAt, messages[0].Timestamp)

	invalid := strings.Replace(geminiSinglePromptExport, "-04:00", "-04:00junk", 1)
	require.NoError(t, os.WriteFile(path, []byte(invalid), 0o644))
	stats, err = ImportGeminiApps(t.Context(), d, root, "", nil)
	require.ErrorContains(t, err, "no admissible Prompted records")
	assert.Equal(t, ImportStats{Errors: 1}, stats)
	page, err = d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	require.Len(t, page.Sessions, 1)
	assert.Equal(t, stored.ID, page.Sessions[0].ID)
}

func TestImportGeminiAppsPersistenceGuards(t *testing.T) {
	t.Run("unchanged and superset preserve revision", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, "MyActivity.json")
		initial := geminiSinglePromptExport
		require.NoError(t, os.WriteFile(path, []byte(initial), 0o644))
		d := testDB(t)
		require.True(t, d.HasFTS(t.Context()))
		indexing := 0
		first, err := ImportGeminiApps(t.Context(), d, root, "", &ImportCallbacks{
			OnIndexing: func() { indexing++ },
		})
		require.NoError(t, err)
		assert.Equal(t, 1, first.Imported)
		assert.Equal(t, 1, indexing)

		page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
		require.NoError(t, err)
		require.Len(t, page.Sessions, 1)
		id := page.Sessions[0].ID
		stored, err := d.GetSessionFull(t.Context(), id)
		require.NoError(t, err)
		require.NotNil(t, stored.TranscriptRevision)
		revision := *stored.TranscriptRevision

		indexing = 0
		unchanged, err := ImportGeminiApps(t.Context(), d, root, "", &ImportCallbacks{
			OnIndexing: func() { indexing++ },
		})
		require.NoError(t, err)
		assert.Equal(t, 1, unchanged.Skipped)
		assert.Zero(t, indexing)
		stored, err = d.GetSessionFull(t.Context(), id)
		require.NoError(t, err)
		require.NotNil(t, stored.TranscriptRevision)
		assert.Equal(t, revision, *stored.TranscriptRevision)

		require.NoError(t, os.WriteFile(path, []byte(geminiActivityExport), 0o644))
		indexing = 0
		superset, err := ImportGeminiApps(t.Context(), d, root, "", &ImportCallbacks{
			OnIndexing: func() { indexing++ },
		})
		require.NoError(t, err)
		assert.Equal(t, 1, superset.Imported)
		assert.Equal(t, 4, superset.Skipped)
		assert.Equal(t, 1, indexing)
		stored, err = d.GetSessionFull(t.Context(), id)
		require.NoError(t, err)
		require.NotNil(t, stored.TranscriptRevision)
		assert.Equal(t, revision, *stored.TranscriptRevision)
	})

	t.Run("excluded sessions stay excluded", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, "MyActivity.json")
		fixture := geminiSinglePromptExport
		require.NoError(t, os.WriteFile(path, []byte(fixture), 0o644))
		d := testDB(t)
		_, err := ImportGeminiApps(t.Context(), d, root, "", nil)
		require.NoError(t, err)
		page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
		require.NoError(t, err)
		require.Len(t, page.Sessions, 1)
		id := page.Sessions[0].ID
		require.NoError(t, d.DeleteSession(t.Context(), id))
		assert.True(t, d.IsSessionExcluded(t.Context(), id))

		indexing := 0
		stats, err := ImportGeminiApps(t.Context(), d, root, "", &ImportCallbacks{
			OnIndexing: func() { indexing++ },
		})
		require.NoError(t, err)
		assert.Equal(t, 1, stats.Skipped)
		assert.Zero(t, stats.Errors)
		assert.Empty(t, stats.Refusals)
		assert.Zero(t, indexing)
		page, err = d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
		require.NoError(t, err)
		assert.Empty(t, page.Sessions)
	})
}

func TestImportGeminiAppsFailedMessageWrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MyActivity.json")
	require.NoError(t, os.WriteFile(path, []byte(geminiSinglePromptExport), 0o644))
	d := testDB(t)
	ctx := t.Context()
	_, err := ImportGeminiApps(ctx, d, root, "", nil)
	require.NoError(t, err)
	before, err := d.ListSessions(ctx, db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	require.Len(t, before.Sessions, 1)
	id := before.Sessions[0].ID
	session, err := d.GetSessionFull(ctx, id)
	require.NoError(t, err)
	messages, err := d.GetAllMessages(ctx, id)
	require.NoError(t, err)
	require.NotEmpty(t, messages)
	_, err = d.PinMessage(ctx, id, messages[0].ID, nil)
	require.NoError(t, err)
	pins, err := d.GetPinnedMessageIDs(ctx, id)
	require.NoError(t, err)
	failMessageWrites(t, d)
	input := strings.ReplaceAll(geminiActivityExport, "first answer", "updated answer")
	require.NoError(t, os.WriteFile(path, []byte(input), 0o644))
	stats, err := ImportGeminiApps(ctx, d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Errors)
	assert.Len(t, stats.Refusals, 2)
	for _, refusal := range stats.Refusals {
		assert.Equal(t, RefusalTransient, refusal.Reason)
	}
	after, err := d.ListSessions(ctx, db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	assert.Len(t, after.Sessions, 1)
	stored, err := d.GetSessionFull(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, session, stored)
	storedMessages, err := d.GetAllMessages(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, messages, storedMessages)
	storedPins, err := d.GetPinnedMessageIDs(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, pins, storedPins)
}

func TestImportGeminiAppsReportsTrashedSession(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "MyActivity.json"), []byte(geminiSinglePromptExport), 0o644))
	d := testDB(t)
	_, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	page, err := d.ListSessions(t.Context(), db.SessionFilter{Agent: "gemini-apps"})
	require.NoError(t, err)
	require.Len(t, page.Sessions, 1)
	id := page.Sessions[0].ID
	require.NoError(t, d.SoftDeleteSession(t.Context(), id))
	stats, err := ImportGeminiApps(t.Context(), d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.Errors)
	assert.Equal(t, []ImportRefusal{{SessionID: id, Reason: RefusalTrashed}}, stats.Refusals)
}

func TestImportGeminiAppsJSONReimportKeepsHTMLHistory(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	d := testDB(t)
	// A session saved by the retired HTML importer for the same first prompt.
	const htmlID = "gemini-apps:c50d92f4a7d43e71e1d3a0507ae9f20d9729f52a3c2dbf3e3bd1b98842672e05"
	const started = "2025-01-02T20:04:05Z"
	_, err := d.WriteSessionBatchContext(ctx, []db.SessionBatchWrite{{
		Session: db.Session{
			ID: htmlID, Agent: "gemini-apps", Project: "gemini.google.com",
			StartedAt: new(started), EndedAt: new(started), MessageCount: 1, UserMessageCount: 1,
		},
		Messages: []db.Message{{SessionID: htmlID, Role: "user", Content: "First prompt", Timestamp: started}},
	}})
	require.NoError(t, err)
	filter := db.SessionFilter{Agent: "gemini-apps"}

	require.NoError(t, os.WriteFile(filepath.Join(root, "MyActivity.json"), []byte(`[
	  {"header":"Gemini Apps","title":"Prompted Follow-up","time":"2025-01-03T20:04:05Z",
	   "details":[{"url":"https://gemini.google.com/app/0123456789abcdef"}],"safeHtmlItem":[{"html":"<p>Follow-up answer</p>"}]},
	  {"header":"Gemini Apps","title":"Prompted First prompt","time":"2025-01-02T20:04:05Z",
	   "details":[{"url":"https://gemini.google.com/app/0123456789abcdef"}]}
	]`), 0o644))
	stats, err := ImportGeminiApps(ctx, d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, ImportStats{Imported: 1}, stats)

	stats, err = ImportGeminiApps(ctx, d, root, "", nil)
	require.NoError(t, err)
	assert.Equal(t, ImportStats{Skipped: 1}, stats)

	after, err := d.ListSessions(ctx, filter)
	require.NoError(t, err)
	require.Len(t, after.Sessions, 2)
	htmlMessages, err := d.GetAllMessages(ctx, htmlID)
	require.NoError(t, err)
	require.Len(t, htmlMessages, 1)
	assert.Equal(t, "First prompt", htmlMessages[0].Content)
	messages, err := d.GetAllMessages(ctx, "gemini-apps:takeout:0123456789abcdef")
	require.NoError(t, err)
	require.Len(t, messages, 3)
	assert.Equal(t, "First prompt", messages[0].Content)
	assert.Equal(t, "Follow-up", messages[1].Content)
	assert.Equal(t, "Follow-up answer", messages[2].Content)
}

func TestImportGeminiAppsJSONArchivesImagesAcrossPartsAndUpgradesText(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	dir := filepath.Join(root, "Takeout", "My Activity", "Gemini Apps")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	part2 := filepath.Join(root, "Takeout 2", "My Activity", "Gemini Apps")
	require.NoError(t, os.MkdirAll(part2, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(part2, "MyActivity.html"), []byte("unrelated HTML"), 0o600))
	otherProduct := filepath.Join(root, "Takeout 2", "My Activity", "Search")
	require.NoError(t, os.MkdirAll(otherProduct, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(otherProduct, "MyActivity.json"), []byte("invalid JSON"), 0o600))
	activity := filepath.Join(dir, "MyActivity.json")
	require.NoError(t, os.WriteFile(activity, []byte(`[
	  {"header":"Gemini Apps","title":"Prompted Review these","time":"2025-01-02T20:04:05Z",
	   "details":[{"url":"https://gemini.google.com/app/0123456789abcdef"}],
	   "attachedFiles":["café.png","mangled-38ab123456789abc.jpeg","missing.png",
	                    "uncertain-0123456789abcdef.png","conflict.png","paper.pdf","vector.svg","../outside.png"],
	   "imageFile":"café.png","safeHtmlItem":[{"html":"<p>First answer</p>"}]},
	  {"header":"Gemini Apps","title":"Prompted ","time":"2025-01-03T20:04:05Z",
	   "details":[{"url":"https://gemini.google.com/app/0123456789abcdef"}],"imageFile":"repeat.png"},
	  {"header":"Gemini Apps","title":"Prompted ","time":"2025-01-01T20:04:05Z",
	   "details":[{"url":"https://gemini.google.com/app/abcdef0123456789"}],
	   "attachedFiles":["repeat.png","missing.png"]}
	]`), 0o600))

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var pngBytes, jpegBytes, otherPNG bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, img))
	require.NoError(t, jpeg.Encode(&jpegBytes, img, nil))
	img.Pix[3] = 255
	require.NoError(t, png.Encode(&otherPNG, img))
	for name, body := range map[string][]byte{
		"repeat.png":                  pngBytes.Bytes(),
		"conflict.png":                pngBytes.Bytes(),
		"short-38ab123456789abc.jpeg": jpegBytes.Bytes(),
		"left-0123456789abcdef.png":   pngBytes.Bytes(),
		"paper.pdf":                   []byte("synthetic PDF"),
		"vector.svg":                  []byte("<svg/>"),
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), body, 0o600))
	}
	for name, body := range map[string][]byte{
		"cafe\u0301.png":                  pngBytes.Bytes(),
		"repeat.png":                      pngBytes.Bytes(),
		"truncated-38ab123456789abc.jpeg": jpegBytes.Bytes(),
		"right-0123456789abcdef.png":      otherPNG.Bytes(),
		"conflict.png":                    otherPNG.Bytes(),
	} {
		require.NoError(t, os.WriteFile(filepath.Join(part2, name), body, 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(otherProduct, "missing.png"), pngBytes.Bytes(), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "..", "outside.png"), pngBytes.Bytes(), 0o600))

	d := testDB(t)
	const id = "gemini-apps:takeout:0123456789abcdef"
	// The old importer saved the same JSON with filenames in every slot.
	initial, err := ImportGeminiApps(ctx, d, root, "", nil)
	require.NoError(t, err)
	require.Equal(t, ImportStats{Imported: 2}, initial)
	before, err := d.GetAllMessages(ctx, id)
	require.NoError(t, err)
	require.Len(t, before, 3)
	assert.Equal(t, "Review these\nAttachment: café.png\nAttachment: mangled-38ab123456789abc.jpeg"+
		"\nAttachment: missing.png\nAttachment: uncertain-0123456789abcdef.png\nAttachment: conflict.png\nAttachment: paper.pdf"+
		"\nAttachment: vector.svg\nAttachment: ../outside.png", before[0].Content)
	assert.Equal(t, "Attachment: repeat.png", before[2].Content)

	assetsDir := t.TempDir()
	pngName := fmt.Sprintf("%x.png", sha256.Sum256(pngBytes.Bytes()))
	jpegName := fmt.Sprintf("%x.jpg", sha256.Sum256(jpegBytes.Bytes()))
	pngLink := "![image](asset://" + pngName + ")"
	jpegLink := "![image](asset://" + jpegName + ")"

	upgraded, err := ImportGeminiApps(ctx, d, root, assetsDir, nil)
	require.NoError(t, err)
	assert.Equal(t, ImportStats{Updated: 2}, upgraded)
	after, err := d.GetAllMessages(ctx, id)
	require.NoError(t, err)
	require.Len(t, after, 3)
	assert.Equal(t, "Review these\n"+pngLink+"\n"+jpegLink+
		"\nAttachment: missing.png\nAttachment: uncertain-0123456789abcdef.png\nAttachment: conflict.png\nAttachment: paper.pdf"+
		"\nAttachment: vector.svg\nAttachment: ../outside.png", after[0].Content)
	assert.Equal(t, before[1].Content, after[1].Content)
	assert.Equal(t, before[1].Role, after[1].Role)
	assert.Equal(t, before[1].Timestamp, after[1].Timestamp)
	assert.Equal(t, pngLink, after[2].Content)

	session, err := d.GetSessionFull(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, session)
	assert.Equal(t, new("Review these"), session.SessionName)
	assert.Equal(t, new("Review these"), session.FirstMessage)

	const imageOnlyID = "gemini-apps:takeout:abcdef0123456789"
	imageOnly, err := d.GetSessionFull(ctx, imageOnlyID)
	require.NoError(t, err)
	require.NotNil(t, imageOnly)
	assert.Equal(t, new("Attachment: repeat.png"), imageOnly.SessionName)
	assert.Equal(t, new("Attachment: repeat.png"), imageOnly.FirstMessage)
	imageMessages, err := d.GetAllMessages(ctx, imageOnlyID)
	require.NoError(t, err)
	require.Len(t, imageMessages, 1)
	assert.Equal(t, pngLink+"\nAttachment: missing.png", imageMessages[0].Content)

	// The previous importer used the rendered first message as both labels.
	// Reimport must repair them even when the saved images already match.
	imageOnly.SessionName = &imageMessages[0].Content
	imageOnly.FirstMessage = &imageMessages[0].Content
	require.NoError(t, d.UpsertSession(ctx, *imageOnly))

	repeated, err := ImportGeminiApps(ctx, d, root, assetsDir, nil)
	require.NoError(t, err)
	assert.Equal(t, ImportStats{Skipped: 2}, repeated)
	replayed, err := d.GetAllMessages(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, after, replayed)
	imageOnly, err = d.GetSessionFull(ctx, imageOnlyID)
	require.NoError(t, err)
	require.NotNil(t, imageOnly)
	assert.Equal(t, new("Attachment: repeat.png"), imageOnly.SessionName)
	assert.Equal(t, new("Attachment: repeat.png"), imageOnly.FirstMessage)

	files, err := os.ReadDir(assetsDir)
	require.NoError(t, err)
	require.Len(t, files, 2)
	for name, want := range map[string][]byte{pngName: pngBytes.Bytes(), jpegName: jpegBytes.Bytes()} {
		body, err := os.ReadFile(filepath.Join(assetsDir, name))
		require.NoError(t, err)
		assert.Equal(t, want, body)
	}
}
