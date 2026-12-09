package db

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"
)

// TestSearchContentCJKSubstring verifies Korean, Chinese, and Japanese
// substring search through DB.SearchContent (the public path used by the HTTP
// API and MCP search_content tool), covering 1-, 2-, and 3+-character queries,
// mid-word substrings, mixed CJK + ASCII, Japanese kana/kanji, full-width
// characters, 4-byte UTF-8 CJK ideographs, LIKE wildcards, long patterns, and
// NFC/NFD Korean. It verifies both index routing (trigram for 3+ runes, LIKE
// scan fallback for 1-2 runes) and exact parity when the trigram index is
// dropped.
func TestSearchContentCJKSubstring(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()

	const nfcHangul = "한글"
	nfdHangul := norm.NFD.String(nfcHangul)

	// Synthetic messages covering Korean, Chinese, Japanese, mixed CJK+ASCII,
	// full-width forms, 4-byte UTF-8 CJK Extension B, punctuation/wildcards,
	// and NFC vs NFD Hangul.
	longKorean := "합성된 긴 한국어 테스트 문장입니다. 데이터베이스 인덱스와 쿼리 최적화를 검증합니다."
	msgs := [][2]string{
		/* 0 */ {"user", "서울 의과대학 입학 시험과 의대 본과 과정을 정리해 주세요."},
		/* 1 */ {"assistant", "React 컴포넌트 상태 관리와 Go 언어 동시성 패턴을 비교했습니다."},
		/* 2 */ {"user", "오늘 설정 \"의대\" 필터와 50%의 할인율, 500의 차이를 확인합니다."},
		/* 3 */ {"assistant", "请验证中文搜索和数据库索引功能，支持路径\\中文以及SQLite中文集成。"},
		/* 4 */ {"user", "这份材料讨论国法体系与测试数据。"},
		/* 5 */ {"assistant", "東京タワーと東京駅の周辺でデータベース構築と漢字変換処理を確認します。"},
		/* 6 */ {"user", "ひらがなとカタカナの変換、パッケージ管理、東京_駅と東京A駅の比較。"},
		/* 7 */ {"assistant", "全角テスト：ＡＰＩ設定、Ｒｅａｃｔ\u3000Ｗｏｒｌｄ、２０２６年、（テスト）、１００％、半角ﾃｽﾄ。"},
		/* 8 */ {"user", "小文字の全角ａｐｉ設定と「東京」の引用。"},
		/* 9 */ {"assistant", "NFC 저장 예시: " + nfcHangul + " 문서와 검색기 모듈."},
		/* 10 */ {"user", "NFD 저장 예시: " + nfdHangul + " 파일명 테스트."},
		/* 11 */ {"assistant", longKorean},
		/* 12 */ {"user", "拡張漢字の例: 𠮷山駅の看板表記テスト。"},
		// Distractors: separated mixed-script words (must not match literal
		// "React 컴포넌트" in substring mode) and reversed character order.
		/* 13 */ {"assistant", "React 상태 관리와 별도의 컴포넌트 설명."},
		/* 14 */ {"user", "대의 명분과 京東 방향, 文中 내용, ならが, タカナ."},
	}
	seedSearchSession(t, d, "cjk-s1", "proj-cjk", msgs)
	requireSubstringIndexIntact(t, d)
	// Raise message_count so selective 3+-rune patterns take message_trigram_fts
	// rather than falling back due to the 1/4 scope-share threshold.
	countMessagesForSubstringIndex(t, d, "cjk-s1")

	type cjkCase struct {
		name            string
		useDefaultMode  bool
		pattern         string
		wantOrdinals    []int
		wantSnippetText string // literal expected in snippet (optional)
		expectTrigram   bool   // true when 3+-rune pattern should engage message_trigram_fts
	}

	cases := []cjkCase{
		// 1-character queries (must bypass trigram and match via LIKE fallback)
		{name: "ko 1-char", pattern: "의", wantOrdinals: []int{0, 2, 13, 14}, expectTrigram: false},
		{name: "zh 1-char", pattern: "中", wantOrdinals: []int{3, 14}, expectTrigram: false},
		{name: "ja kanji 1-char", pattern: "東", wantOrdinals: []int{5, 6, 8, 14}, expectTrigram: false},
		{name: "ja hiragana 1-char", pattern: "ひ", wantOrdinals: []int{6}, expectTrigram: false},
		{name: "ja katakana 1-char", pattern: "タ", wantOrdinals: []int{5, 6, 14}, expectTrigram: false},
		{name: "full-width 1-char", pattern: "Ａ", wantOrdinals: []int{7}, expectTrigram: false},
		{name: "4-byte CJK ext-B 1-char", pattern: "𠮷", wantOrdinals: []int{12}, wantSnippetText: "𠮷", expectTrigram: false},

		// 2-character queries (must bypass trigram and match via LIKE fallback)
		{name: "ko 2-char default mode", useDefaultMode: true, pattern: "의대", wantOrdinals: []int{0, 2}, wantSnippetText: "의대", expectTrigram: false},
		{name: "zh 2-char", pattern: "中文", wantOrdinals: []int{3}, wantSnippetText: "中文", expectTrigram: false},
		{name: "ja kanji 2-char", pattern: "東京", wantOrdinals: []int{5, 6, 8}, wantSnippetText: "東京", expectTrigram: false},
		{name: "ja hiragana 2-char miss", pattern: "かな", wantOrdinals: nil, expectTrigram: false},
		{name: "ja hiragana 2-char hit", pattern: "ひら", wantOrdinals: []int{6}, wantSnippetText: "ひら", expectTrigram: false},
		{name: "ja katakana 2-char", pattern: "カタ", wantOrdinals: []int{6}, wantSnippetText: "カタ", expectTrigram: false},
		{name: "full-width 2-char", pattern: "ＡＰ", wantOrdinals: []int{7}, wantSnippetText: "ＡＰ", expectTrigram: false},
		// 2 runes (7 UTF-8 bytes): rune count < 3 must still bypass trigram.
		{name: "4-byte CJK ext-B 2-char", pattern: "𠮷山", wantOrdinals: []int{12}, wantSnippetText: "𠮷山", expectTrigram: false},

		// 3+-character queries (must engage message_trigram_fts)
		{name: "ko 3-char default mode", useDefaultMode: true, pattern: "검색기", wantOrdinals: []int{9}, wantSnippetText: "검색기", expectTrigram: true},
		{name: "ko 4-char", pattern: "의과대학", wantOrdinals: []int{0}, wantSnippetText: "의과대학", expectTrigram: true},
		{name: "zh 3-char", pattern: "数据库", wantOrdinals: []int{3}, wantSnippetText: "数据库", expectTrigram: true},
		{name: "zh 4-char", pattern: "中文搜索", wantOrdinals: []int{3}, wantSnippetText: "中文搜索", expectTrigram: true},
		{name: "ja kanji 3-char", pattern: "東京駅", wantOrdinals: []int{5}, wantSnippetText: "東京駅", expectTrigram: true},
		{name: "ja kanji 6-char", pattern: "漢字変換処理", wantOrdinals: []int{5}, wantSnippetText: "漢字変換処理", expectTrigram: true},
		{name: "ja hiragana 4-char", pattern: "ひらがな", wantOrdinals: []int{6}, wantSnippetText: "ひらがな", expectTrigram: true},
		{name: "ja katakana dakuten+prolonged", pattern: "データベース", wantOrdinals: []int{5}, wantSnippetText: "データベース", expectTrigram: true},
		{name: "ja katakana small+handakuten", pattern: "パッケージ", wantOrdinals: []int{6}, wantSnippetText: "パッケージ", expectTrigram: true},
		{name: "ja kanji+katakana", pattern: "東京タワー", wantOrdinals: []int{5}, wantSnippetText: "東京タワー", expectTrigram: true},
		{name: "4-byte CJK ext-B 3-char", pattern: "𠮷山駅", wantOrdinals: []int{12}, wantSnippetText: "𠮷山駅", expectTrigram: true},

		// Mid-word substrings (both 2-char LIKE fallback and 3+-char trigram)
		{name: "ko mid-word 2-char", pattern: "포넌", wantOrdinals: []int{1, 13}, wantSnippetText: "포넌", expectTrigram: false},
		{name: "ko mid-word 3-char", pattern: "과대학", wantOrdinals: []int{0}, wantSnippetText: "과대학", expectTrigram: true},
		{name: "zh mid-word 2-char", pattern: "据库", wantOrdinals: []int{3}, wantSnippetText: "据库", expectTrigram: false},
		{name: "zh mid-word 3-char", pattern: "据库索", wantOrdinals: []int{3}, wantSnippetText: "据库索", expectTrigram: true},
		{name: "ja mid-word 2-char", pattern: "京タ", wantOrdinals: []int{5}, wantSnippetText: "京タ", expectTrigram: false},
		{name: "ja mid-word 3-char", pattern: "らがな", wantOrdinals: []int{6}, wantSnippetText: "らがな", expectTrigram: true},
		{name: "ja mid-word katakana 3-char", pattern: "ータベ", wantOrdinals: []int{5}, wantSnippetText: "ータベ", expectTrigram: true},

		// Mixed CJK + ASCII (including ASCII case-folding; must not match separated words in ordinal 13)
		{name: "mixed exact React+ko", pattern: "React 컴포넌트", wantOrdinals: []int{1}, wantSnippetText: "React 컴포넌트", expectTrigram: true},
		{name: "mixed lowercase react+ko", pattern: "react 컴포넌트", wantOrdinals: []int{1}, wantSnippetText: "React 컴포넌트", expectTrigram: true},
		{name: "mixed uppercase REACT+ko", pattern: "REACT 컴포넌트", wantOrdinals: []int{1}, wantSnippetText: "React 컴포넌트", expectTrigram: true},
		{name: "mixed Go+ko", pattern: "Go 언어", wantOrdinals: []int{1}, wantSnippetText: "Go 언어", expectTrigram: true},
		{name: "mixed SQLite+zh", pattern: "sqlite中文", wantOrdinals: []int{3}, wantSnippetText: "SQLite中文", expectTrigram: true},

		// Full-width characters and half-width katakana
		{name: "full-width latin upper", pattern: "ＡＰＩ", wantOrdinals: []int{7}, wantSnippetText: "ＡＰＩ", expectTrigram: true},
		{name: "full-width latin lower stays distinct", pattern: "ａｐｉ", wantOrdinals: []int{8}, wantSnippetText: "ａｐｉ", expectTrigram: true},
		{name: "full-width digits", pattern: "２０２６年", wantOrdinals: []int{7}, wantSnippetText: "２０２６年", expectTrigram: true},
		{name: "full-width parens+kana", pattern: "（テスト）", wantOrdinals: []int{7}, wantSnippetText: "（テスト）", expectTrigram: true},
		{name: "full-width percent", pattern: "１００％", wantOrdinals: []int{7}, wantSnippetText: "１００％", expectTrigram: true},
		{name: "full-width colon", pattern: "テスト：ＡＰＩ", wantOrdinals: []int{7}, wantSnippetText: "テスト：ＡＰＩ", expectTrigram: true},
		{name: "full-width ideographic space", pattern: "Ｒｅａｃｔ\u3000Ｗｏｒｌｄ", wantOrdinals: []int{7}, wantSnippetText: "Ｒｅａｃｔ\u3000Ｗｏｒｌｄ", expectTrigram: true},
		{name: "japanese corner brackets", pattern: "「東京」", wantOrdinals: []int{8}, wantSnippetText: "「東京」", expectTrigram: true},
		{name: "half-width katakana", pattern: "ﾃｽﾄ", wantOrdinals: []int{7}, wantSnippetText: "ﾃｽﾄ", expectTrigram: true},

		// LIKE wildcards & embedded quotes with CJK
		{name: "wildcard underscore literal", pattern: "東京_駅", wantOrdinals: []int{6}, wantSnippetText: "東京_駅", expectTrigram: true},
		{name: "wildcard percent literal", pattern: "50%의", wantOrdinals: []int{2}, wantSnippetText: "50%의", expectTrigram: true},
		{name: "wildcard backslash literal", pattern: `路径\中文`, wantOrdinals: []int{3}, wantSnippetText: `路径\中文`, expectTrigram: true},
		{name: "embedded ascii quotes", pattern: `설정 "의대"`, wantOrdinals: []int{2}, wantSnippetText: `설정 "의대"`, expectTrigram: true},
		{name: "outer quotes stripped on 2-char CJK", pattern: `"의대"`, wantOrdinals: []int{0, 2}, wantSnippetText: "의대", expectTrigram: false},

		// Long CJK pattern (> 32 trigrams cap)
		{name: "long ko >32 runes", pattern: longKorean, wantOrdinals: []int{11}, wantSnippetText: "데이터베이스", expectTrigram: true},

		// NFC vs NFD Korean: storage does not normalize Unicode forms, so NFC
		// matches NFC and NFD matches NFD without cross-form false positives.
		{name: "ko NFC matches NFC only", pattern: nfcHangul, wantOrdinals: []int{9}, wantSnippetText: nfcHangul, expectTrigram: false},
		{name: "ko NFD matches NFD only", pattern: nfdHangul, wantOrdinals: []int{10}, wantSnippetText: nfdHangul, expectTrigram: true},

		// Negative cases (must return 0 hits)
		{name: "ko miss", pattern: "존재하지않음", wantOrdinals: nil, expectTrigram: true},
		{name: "zh miss 2-char", pattern: "巴黎", wantOrdinals: nil, expectTrigram: false},
		{name: "ja miss 3-char", pattern: "京都駅", wantOrdinals: nil, expectTrigram: true},
	}

	runAll := func(t *testing.T, checkRouting bool) map[string][]int {
		t.Helper()
		results := make(map[string][]int, len(cases))
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				mode := "substring"
				if tc.useDefaultMode {
					mode = ""
				}
				if checkRouting {
					f := ContentSearchFilter{Pattern: tc.pattern, Mode: mode, Sources: []string{"messages"}}
					f, _, _ = routeContentWords(f)
					cands, err := testSubstringCandidates(t, d, ctx, f, []string{f.Pattern})
					require.NoError(t, err)
					usedTrigram := cands.message.sql != "" || cands.message.empty
					assert.Equal(t, tc.expectTrigram, usedTrigram, "trigram routing for %q", tc.pattern)
				}

				page, err := d.SearchContent(ctx, ContentSearchFilter{
					Pattern: tc.pattern,
					Mode:    mode,
					Limit:   50,
				})
				require.NoError(t, err, "SearchContent(%q)", tc.pattern)

				var gotOrdinals []int
				for _, m := range page.Matches {
					assert.Equal(t, "cjk-s1", m.SessionID)
					assert.Equal(t, "message", m.Location)
					assert.True(t, utf8.ValidString(m.Snippet), "snippet must be valid UTF-8 for %q", tc.pattern)
					if tc.wantSnippetText != "" {
						assert.Contains(t, m.Snippet, tc.wantSnippetText, "snippet for %q", tc.pattern)
					}
					gotOrdinals = append(gotOrdinals, m.Ordinal)
				}
				assert.Equal(t, tc.wantOrdinals, gotOrdinals, "ordinals for %q", tc.pattern)
				results[tc.name] = gotOrdinals
			})
		}
		return results
	}

	indexedResults := runAll(t, true)

	// Single-session scope always bypasses trigram and uses LIKE directly;
	// spot-check 1-, 2-, and 3+-char CJK queries against it.
	for _, tc := range []struct {
		pattern      string
		wantOrdinals []int
	}{
		{"中", []int{3, 14}},
		{"東京", []int{5, 6, 8}},
		{"React 컴포넌트", []int{1}},
	} {
		page, err := d.SearchContent(ctx, ContentSearchFilter{
			Pattern:   tc.pattern,
			Mode:      "substring",
			SessionID: "cjk-s1",
			Limit:     50,
		})
		require.NoError(t, err, "session-scoped %q", tc.pattern)
		var got []int
		for _, m := range page.Matches {
			got = append(got, m.Ordinal)
		}
		assert.Equal(t, tc.wantOrdinals, got, "session-scoped %q", tc.pattern)
	}

	// Drop the trigram substring index and verify the pure LIKE scan produces
	// identical results for every CJK case.
	for _, stmt := range dropSubstringIndexSQL {
		_, err := d.getWriter().Exec(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	require.False(t, d.hasSubstringIndex(ctx, d.getReader()))

	scanResults := runAll(t, false)
	assert.Equal(t, indexedResults, scanResults, "indexed search must match pure LIKE scan")
}

// TestSearchContentCJKMultiSourceAndPackedTools verifies CJK substring search
// across thinking text, dialogue projection, tool_input, tool_result (both
// legacy result_content and tool_result_events), and large (>= 8 KiB) packed
// tool rows for 1-, 2-, and 3+-character patterns.
func TestSearchContentCJKMultiSourceAndPackedTools(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()

	insertSession(t, d, "cjk-sources", "proj-cjk", func(s *Session) {
		s.Agent = "claude"
		s.UserMessageCount = 2
	})
	// Large tool output (>= 8 KiB) to exercise trigramPacker with non-ASCII CJK
	// including 4-byte UTF-8 ideographs.
	largePadding := strings.Repeat("log line status=ok latency=12ms\n", 300)
	// Add enough non-matching tool rows (>= 4x matches) so 3+-char tool queries
	// clear the 1/4 selectivity threshold and actually read tool_*_trigram_fts.
	toolCalls := []ToolCall{
		{
			ToolName:      "Bash",
			Category:      "Bash",
			ToolUseID:     "tc-1",
			InputJSON:     `{"query":"東京タワー検索"}`,
			ResultContent: largePadding + "결과: React 컴포넌트 빌드 성공 𠮷山駅\n" + largePadding,
		},
		{
			ToolName:  "Bash",
			Category:  "Bash",
			ToolUseID: "tc-2",
			InputJSON: `{"query":"中文"}`,
			ResultEvents: []ToolResultEvent{{
				ToolUseID:  "tc-2",
				Source:     "stdout",
				Status:     "success",
				Content:    largePadding + "输出: 数据库索引完成\n" + largePadding,
				EventIndex: 0,
			}},
		},
	}
	for i := range 6 {
		id := fmt.Sprintf("tc-pad-%d", i)
		toolCalls = append(toolCalls, ToolCall{
			ToolName:      "Bash",
			Category:      "Bash",
			ToolUseID:     id,
			InputJSON:     `{"cmd":"echo pad"}`,
			ResultContent: "pad output",
			ResultEvents: []ToolResultEvent{{
				ToolUseID:  id,
				Source:     "stdout",
				Status:     "success",
				Content:    "pad event",
				EventIndex: 0,
			}},
		})
	}
	require.NoError(t, d.ReplaceSessionMessages(ctx, "cjk-sources", []Message{
		{
			SessionID:    "cjk-sources",
			Ordinal:      0,
			Role:         "assistant",
			Content:      "한국어 답변 [Thinking]\n日本語の思考プロセス\n[/Thinking]",
			DialogueText: new("한국어 답변"),
			ThinkingText: "日本語の思考プロセス",
			Timestamp:    "2026-05-20T12:00:00Z",
		},
		{
			SessionID: "cjk-sources",
			Ordinal:   1,
			Role:      "assistant",
			Content:   "tool call turn",
			Timestamp: "2026-05-20T12:00:01Z",
			ToolCalls: toolCalls,
		},
	}))
	countMessagesForSubstringIndex(t, d, "cjk-sources")

	// Rebuild tool substring index from scratch so the >= 8 KiB rows go through
	// packLargeToolSubstringRowsTx / trigramPacker.
	dropToolSubstringIndexForTest(t, d)
	var builder *toolSubstringBuilder
	for {
		done, err := repairToolSubstringBatch(ctx, d.getWriter(), &builder)
		require.NoError(t, err)
		if done {
			break
		}
	}
	require.True(t, hasToolSubstringIndex(ctx, d.getReader()))

	// Confirm the tool trigram indexes are actually engaged for 3+-char CJK on
	// packed large rows, and bypassed for 2-char CJK.
	for _, tc := range []struct {
		name, pattern, source string
		filter                func(substringCandidateFilters) substringFilter
		wantIndexed           bool
	}{
		{
			name: "packed tool result", pattern: "React 컴포넌트", source: "tool_result",
			filter: func(c substringCandidateFilters) substringFilter { return c.toolResult }, wantIndexed: true,
		},
		{
			name: "packed tool event", pattern: "数据库索引", source: "tool_result",
			filter: func(c substringCandidateFilters) substringFilter { return c.toolEvent }, wantIndexed: true,
		},
		{
			name: "short tool input", pattern: "中文", source: "tool_input",
			filter: func(c substringCandidateFilters) substringFilter { return c.toolInput }, wantIndexed: false,
		},
	} {
		t.Run(tc.name+" routing", func(t *testing.T) {
			candidates, err := testSubstringCandidates(t, d, ctx, ContentSearchFilter{
				Pattern: tc.pattern,
				Sources: []string{tc.source},
			}, []string{tc.pattern})
			require.NoError(t, err)
			assert.Equal(t, tc.wantIndexed, tc.filter(candidates).sql != "")
		})
	}

	for _, tc := range []struct {
		name     string
		pattern  string
		wantLocs []string
		wantSnip string
	}{
		{"dialogue 3-char ko", "한국어", []string{"message"}, "한국어"},
		{"dialogue 2-char ko", "답변", []string{"message"}, "답변"},
		{"thinking 3-char ja", "思考プロ", []string{"thinking"}, "思考プロ"},
		{"thinking 2-char ja", "思考", []string{"thinking"}, "思考"},
		{"tool_input 3-char ja", "東京タワー", []string{"tool_input"}, "東京タワー"},
		{"tool_input 2-char zh", "中文", []string{"tool_input"}, "中文"},
		{"packed tool_result mixed ko", "React 컴포넌트", []string{"tool_result"}, "React 컴포넌트"},
		{"packed tool_result 2-char ko", "빌드", []string{"tool_result"}, "빌드"},
		{"packed tool_result 4-byte ext-B", "𠮷山駅", []string{"tool_result"}, "𠮷山駅"},
		{"packed tool_event 3-char zh", "数据库索引", []string{"tool_result"}, "数据库索引"},
		{"packed tool_event 2-char zh", "索引", []string{"tool_result"}, "索引"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, err := d.SearchContent(ctx, ContentSearchFilter{
				Pattern: tc.pattern,
				Mode:    "substring",
				Limit:   20,
			})
			require.NoError(t, err)
			var locs []string
			for _, m := range page.Matches {
				locs = append(locs, m.Location)
				assert.True(t, utf8.ValidString(m.Snippet))
				assert.Contains(t, m.Snippet, tc.wantSnip)
			}
			assert.Equal(t, tc.wantLocs, locs)
		})
	}
}

// TestSearchContentCJKSnippetBoundsUTF8 verifies that snippet windowing around
// CJK matches deep inside long multibyte messages always produces valid UTF-8
// and includes the matched text.
func TestSearchContentCJKSnippetBoundsUTF8(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()

	seedSearchSession(t, d, "cjk-long", "proj-cjk", [][2]string{
		{"user", strings.Repeat("가나다라마바사아자차", 20) + "의대컴포넌트" + strings.Repeat("카타파하가나다라", 20)},
		{"assistant", strings.Repeat("这是中文长文本填充内容", 20) + "数据库索引" + strings.Repeat("后续说明文字内容", 20)},
		{"user", strings.Repeat("あいうえおかきくけこ", 20) + "東京タワー" + strings.Repeat("さしすせそたちつてと", 20)},
	})
	countMessagesForSubstringIndex(t, d, "cjk-long")

	for _, tc := range []struct {
		pattern     string
		wantOrdinal int
	}{
		{"의", 0},
		{"의대", 0},
		{"컴포넌트", 0},
		{"据", 1},
		{"索引", 1},
		{"数据库", 1},
		{"東", 2},
		{"東京", 2},
		{"東京タワー", 2},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			page, err := d.SearchContent(ctx, ContentSearchFilter{
				Pattern: tc.pattern,
				Mode:    "substring",
				Sources: []string{"messages"},
				Limit:   10,
			})
			require.NoError(t, err)
			require.Len(t, page.Matches, 1)
			m := page.Matches[0]
			assert.Equal(t, tc.wantOrdinal, m.Ordinal)
			assert.True(t, utf8.ValidString(m.Snippet), "snippet must be valid UTF-8")
			assert.Contains(t, m.Snippet, tc.pattern)
		})
	}
}

// TestSearchContentCJKTermsAndRegex verifies CJK queries in terms mode
// (including mixed 3+-char trigram-anchored and 1-2-char LIKE-scanned terms,
// all-short terms, and full-width space separators) and regex mode, matching
// index and scan paths.
func TestSearchContentCJKTermsAndRegex(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()

	seedSearchSession(t, d, "cjk-ko", "proj-cjk", [][2]string{
		{"user", "서울 의대 React 컴포넌트 설계 질문"},
		{"assistant", "상태 관리 전략을 설명합니다."},
	})
	seedSearchSession(t, d, "cjk-ja", "proj-cjk", [][2]string{
		{"user", "東京のデータベース設計について"},
		{"assistant", "インデックスとカナ検索を確認しました。"},
	})
	seedSearchSession(t, d, "cjk-zh", "proj-cjk", [][2]string{
		{"user", "请检查中文文档中的数据库"},
		{"assistant", "索引已经更新完成。"},
	})
	for _, id := range []string{"cjk-ko", "cjk-ja", "cjk-zh"} {
		countMessagesForSubstringIndex(t, d, id)
	}

	type modeCase struct {
		name        string
		mode        string
		pattern     string
		wantSession string
	}
	cases := []modeCase{
		{"terms ko 3+ and 2-char", "terms", "React 의대", "cjk-ko"},
		{"terms ko all 2-char", "terms", "서울 의대", "cjk-ko"},
		{"terms ko across turns", "terms", "컴포넌트 상태", "cjk-ko"},
		{"terms ja 3+ and 2-char across turns", "terms", "データベース 東京 カナ", "cjk-ja"},
		{"terms ja full-width space separator", "terms", "東京\u3000データベース", "cjk-ja"},
		{"terms zh 2-char across turns", "terms", "中文 索引", "cjk-zh"},
		{"regex ko 2-char", "regex", "의대", "cjk-ko"},
		{"regex ko mixed case-insensitive ascii", "regex", `(?i)react.*컴포넌트`, "cjk-ko"},
		{"regex ja kanji+kana", "regex", `東京のデータ.*設計`, "cjk-ja"},
		{"regex zh 2-char", "regex", `中文.档`, "cjk-zh"},
	}

	run := func(t *testing.T) {
		t.Helper()
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := ContentSearchFilter{
					Pattern: tc.pattern,
					Mode:    tc.mode,
					Sources: []string{"messages"},
					Limit:   20,
				}
				if tc.mode == "terms" {
					f.Scope = "all"
				}
				page, err := d.SearchContent(ctx, f)
				require.NoError(t, err)
				require.Len(t, page.Matches, 1)
				assert.Equal(t, tc.wantSession, page.Matches[0].SessionID)
				assert.True(t, utf8.ValidString(page.Matches[0].Snippet))
			})
		}
	}

	t.Run("indexed", run)
	for _, stmt := range dropSubstringIndexSQL {
		_, err := d.getWriter().Exec(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	t.Run("scan", run)
}
