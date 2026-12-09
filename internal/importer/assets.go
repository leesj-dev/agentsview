package importer

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"

	"go.kenn.io/agentsview/internal/assets"
	"go.kenn.io/agentsview/internal/ctxio"
)

// AssetIndex maps asset pointer prefixes to file paths on disk.
type AssetIndex struct {
	entries map[string]string
}

// BuildAssetIndex scans an export directory for image assets.
// ChatGPT exports store images in three locations:
//   - dalle-generations/ (DALL-E outputs)
//   - user-*/ directories (user uploads via sediment://)
//   - root directory as file-* (user uploads via file-service://)
func BuildAssetIndex(exportDir string) AssetIndex {
	idx := AssetIndex{entries: make(map[string]string)}

	// DALL-E generated images.
	dalleDir := filepath.Join(exportDir, "dalle-generations")
	scanAssetDir(dalleDir, idx.entries)

	// User uploads in user-*/ subdirectories.
	matches, _ := filepath.Glob(filepath.Join(exportDir, "user-*"))
	for _, m := range matches {
		info, err := os.Stat(m)
		if err == nil && info.IsDir() {
			scanAssetDir(m, idx.entries)
		}
	}

	// User uploads as loose file-* in the root directory.
	scanAssetFiles(exportDir, idx.entries)

	return idx
}

func scanAssetDir(dir string, entries map[string]string) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		name := f.Name()
		prefix := extractAssetPrefix(name)
		if prefix != "" {
			entries[prefix] = filepath.Join(dir, name)
		}
	}
}

// scanAssetFiles indexes only file-* and file_* entries in a
// directory. Used for the root dir where non-asset files exist.
func scanAssetFiles(dir string, entries map[string]string) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		name := f.Name()
		if !strings.HasPrefix(name, "file-") &&
			!strings.HasPrefix(name, "file_") {
			continue
		}
		prefix := extractAssetPrefix(name)
		if prefix != "" {
			entries[prefix] = filepath.Join(dir, name)
		}
	}
}

// extractAssetPrefix gets the stable prefix from filenames like
// "file-abc123-aaaa-bbbb-cccc-dddddddddddd.webp"
func extractAssetPrefix(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	// UUID is 36 chars at end, preceded by hyphen = 37 chars total
	if len(base) > 37 && base[len(base)-37] == '-' {
		return base[:len(base)-37]
	}
	return base
}

// Resolve maps an asset pointer URL to a file path.
func (idx AssetIndex) Resolve(pointer string) (string, bool) {
	var prefix string
	switch {
	case strings.HasPrefix(pointer, "file-service://"):
		prefix = strings.TrimPrefix(pointer, "file-service://")
	case strings.HasPrefix(pointer, "sediment://"):
		prefix = strings.TrimPrefix(pointer, "sediment://")
	default:
		return "", false
	}
	path, ok := idx.entries[prefix]
	return path, ok
}

// Gemini Apps can distribute attachments across multiple Takeout parts.
type geminiAppsAssetResolver struct {
	assetsDir string
	index     geminiAppsAssetIndex
}

type geminiAppsAssetIndex struct {
	exact, normalized, suffix map[string]string
}

var geminiAppsAssetSuffix = regexp.MustCompile(`(?i)-[0-9a-f]{16}$`)

func (r *geminiAppsAssetResolver) resolve(ctx context.Context, dirs []string, name string) string {
	if r.assetsDir == "" || ctx.Err() != nil || !filepath.IsLocal(name) ||
		strings.ContainsAny(name, `/\`) || !isPassiveImage(name) {
		return ""
	}
	if r.index.exact == nil {
		r.index = indexGeminiAppsAssets(ctx, dirs)
	}
	path, ok := r.index.exact[name]
	if !ok {
		path, ok = r.index.normalized[norm.NFC.String(name)]
	}
	if !ok {
		path = r.index.suffix[geminiAppsAssetKey(name)]
	}
	if path == "" {
		return ""
	}
	ref, err := assets.CopyAsset(ctx, path, r.assetsDir)
	if err != nil {
		return ""
	}
	return ref
}

func indexGeminiAppsAssets(ctx context.Context, dirs []string) geminiAppsAssetIndex {
	idx := geminiAppsAssetIndex{
		exact: make(map[string]string), normalized: make(map[string]string), suffix: make(map[string]string),
	}
	digests := make(map[string][sha256.Size]byte)
	add := func(entries map[string]string, key, path string) {
		previous, exists := entries[key]
		if !exists {
			entries[key] = path
		} else if previous != "" {
			oldHash, oldOK := geminiAppsAssetDigest(ctx, digests, previous)
			newHash, newOK := geminiAppsAssetDigest(ctx, digests, path)
			if !oldOK || !newOK || oldHash != newHash {
				entries[key] = "" // Ambiguous. Do not fall back to a weaker match.
			}
		}
	}
	for _, dir := range dirs {
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if ctx.Err() != nil {
				return idx
			}
			name := f.Name()
			if !f.Type().IsRegular() || !isPassiveImage(name) {
				continue
			}
			path := filepath.Join(dir, name)
			add(idx.exact, name, path)
			add(idx.normalized, norm.NFC.String(name), path)
			if key := geminiAppsAssetKey(name); key != "" {
				add(idx.suffix, key, path)
			}
		}
	}
	return idx
}

func geminiAppsAssetDigest(ctx context.Context, digests map[string][sha256.Size]byte, path string) ([sha256.Size]byte, bool) {
	if digest, ok := digests[path]; ok {
		return digest, true
	}
	f, err := os.Open(path)
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, ctxio.Reader{Context: ctx, Reader: f}); err != nil {
		return [sha256.Size]byte{}, false
	}
	digest := [sha256.Size]byte(h.Sum(nil))
	digests[path] = digest
	return digest, true
}

func isPassiveImage(name string) bool {
	_, ok := assets.MediaTypeForExt(strings.ToLower(filepath.Ext(name)))
	return ok
}

// The export can mangle the filename prefix while retaining a stable suffix.
// Keep the extension in the key so a fallback stays within the same format.
func geminiAppsAssetKey(name string) string {
	ext := filepath.Ext(name)
	suffix := geminiAppsAssetSuffix.FindString(strings.TrimSuffix(name, ext))
	if suffix == "" {
		return ""
	}
	return strings.ToLower(suffix + ext)
}
