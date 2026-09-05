package httpx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseMIMEPattern(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		want    *mimePattern
		wantNil bool
	}{
		{
			name:    "wildcard",
			pattern: "*/*",
			want: &mimePattern{
				mainType:   "*",
				subType:    "*",
				isWildcard: true,
			},
		},
		{
			name:    "wildcard with spaces",
			pattern: "  */*  ",
			want: &mimePattern{
				mainType:   "*",
				subType:    "*",
				isWildcard: true,
			},
		},
		{
			name:    "type wildcard",
			pattern: "text/*",
			want: &mimePattern{
				mainType:   "text",
				subType:    "*",
				isWildcard: false,
			},
		},
		{
			name:    "subtype wildcard",
			pattern: "*/json",
			want: &mimePattern{
				mainType:   "*",
				subType:    "json",
				isWildcard: false,
			},
		},
		{
			name:    "exact match",
			pattern: "application/json",
			want: &mimePattern{
				mainType:   "application",
				subType:    "json",
				isWildcard: false,
			},
		},
		{
			name:    "with parameters",
			pattern: "text/html; charset=utf-8",
			want: &mimePattern{
				mainType:   "text",
				subType:    "html",
				isWildcard: false,
			},
		},
		{
			name:    "uppercase",
			pattern: "TEXT/HTML",
			want: &mimePattern{
				mainType:   "text",
				subType:    "html",
				isWildcard: false,
			},
		},
		{
			name:    "mixed case with spaces",
			pattern: "  Application/JSON  ",
			want: &mimePattern{
				mainType:   "application",
				subType:    "json",
				isWildcard: false,
			},
		},
		{
			name:    "invalid - no slash",
			pattern: "application",
			wantNil: true,
		},
		{
			name:    "invalid - empty",
			pattern: "",
			wantNil: true,
		},
		{
			name:    "invalid - only slash",
			pattern: "/",
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseMIMEPattern(tt.pattern)
			if tt.wantNil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tt.want.mainType, got.mainType)
			assert.Equal(t, tt.want.subType, got.subType)
			assert.Equal(t, tt.want.isWildcard, got.isWildcard)
		})
	}
}

func TestNewMIMEMatcher(t *testing.T) {
	tests := []struct {
		name           string
		patterns       []string
		wantPatternsN  int
		wantIsWildcard bool
	}{
		{
			name:           "wildcard only",
			patterns:       []string{"*/*"},
			wantPatternsN:  1,
			wantIsWildcard: true,
		},
		{
			name:           "wildcard among others",
			patterns:       []string{"text/html", "*/*", "application/json"},
			wantPatternsN:  1,
			wantIsWildcard: true,
		},
		{
			name:          "multiple specific types",
			patterns:      []string{"text/html", "application/json", "text/plain"},
			wantPatternsN: 3,
		},
		{
			name:          "with wildcards",
			patterns:      []string{"text/*", "*/json"},
			wantPatternsN: 2,
		},
		{
			name:          "empty patterns",
			patterns:      []string{},
			wantPatternsN: 0,
		},
		{
			name:          "invalid patterns filtered",
			patterns:      []string{"text/html", "invalid", "application/json"},
			wantPatternsN: 2,
		},
		{
			name:          "duplicates allowed",
			patterns:      []string{"text/html", "text/html"},
			wantPatternsN: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matcher := NewMIMEMatcher(tt.patterns)
			require.NotNil(t, matcher)
			assert.Len(t, matcher.patterns, tt.wantPatternsN)
			if tt.wantIsWildcard {
				require.NotEmpty(t, matcher.patterns)
				assert.True(t, matcher.patterns[0].isWildcard)
			}
		})
	}
}

func TestMIMEMatcher_Matches(t *testing.T) {
	tests := []struct {
		name      string
		patterns  []string
		mimeType  string
		wantMatch bool
	}{
		// Wildcard tests
		{
			name:      "wildcard matches anything",
			patterns:  []string{"*/*"},
			mimeType:  "application/json",
			wantMatch: true,
		},
		{
			name:      "wildcard matches with parameters",
			patterns:  []string{"*/*"},
			mimeType:  "text/html; charset=utf-8",
			wantMatch: true,
		},

		// Type wildcard tests
		{
			name:      "type wildcard matches",
			patterns:  []string{"text/*"},
			mimeType:  "text/html",
			wantMatch: true,
		},
		{
			name:      "type wildcard matches different subtype",
			patterns:  []string{"text/*"},
			mimeType:  "text/plain",
			wantMatch: true,
		},
		{
			name:      "type wildcard doesn't match different type",
			patterns:  []string{"text/*"},
			mimeType:  "application/json",
			wantMatch: false,
		},

		// Subtype wildcard tests
		{
			name:      "subtype wildcard matches",
			patterns:  []string{"*/json"},
			mimeType:  "application/json",
			wantMatch: true,
		},
		{
			name:      "subtype wildcard matches different type",
			patterns:  []string{"*/json"},
			mimeType:  "text/json",
			wantMatch: true,
		},
		{
			name:      "subtype wildcard doesn't match different subtype",
			patterns:  []string{"*/json"},
			mimeType:  "application/xml",
			wantMatch: false,
		},

		// Exact match tests
		{
			name:      "exact match",
			patterns:  []string{"application/json"},
			mimeType:  "application/json",
			wantMatch: true,
		},
		{
			name:      "exact match with parameters in input",
			patterns:  []string{"application/json"},
			mimeType:  "application/json; charset=utf-8",
			wantMatch: true,
		},
		{
			name:      "exact match case insensitive",
			patterns:  []string{"application/json"},
			mimeType:  "APPLICATION/JSON",
			wantMatch: true,
		},
		{
			name:      "exact match with spaces",
			patterns:  []string{"application/json"},
			mimeType:  "  application/json  ",
			wantMatch: true,
		},
		{
			name:      "no match different type",
			patterns:  []string{"application/json"},
			mimeType:  "text/html",
			wantMatch: false,
		},

		// Multiple patterns tests
		{
			name:      "matches first pattern",
			patterns:  []string{"text/html", "application/json"},
			mimeType:  "text/html",
			wantMatch: true,
		},
		{
			name:      "matches second pattern",
			patterns:  []string{"text/html", "application/json"},
			mimeType:  "application/json",
			wantMatch: true,
		},
		{
			name:      "no match in multiple patterns",
			patterns:  []string{"text/html", "application/json"},
			mimeType:  "text/plain",
			wantMatch: false,
		},

		// Edge cases
		{
			name:      "invalid mime type",
			patterns:  []string{"text/html"},
			mimeType:  "invalid",
			wantMatch: false,
		},
		{
			name:      "empty mime type",
			patterns:  []string{"text/html"},
			mimeType:  "",
			wantMatch: false,
		},
		{
			name:      "empty main type",
			patterns:  []string{"*/json"},
			mimeType:  "/json",
			wantMatch: false,
		},
		{
			name:      "empty subtype",
			patterns:  []string{"application/*"},
			mimeType:  "application/",
			wantMatch: false,
		},
		{
			name:      "empty subtype with parameters",
			patterns:  []string{"application/*"},
			mimeType:  "application/;charset=utf-8",
			wantMatch: false,
		},
		{
			name:      "empty patterns",
			patterns:  []string{},
			mimeType:  "text/html",
			wantMatch: false,
		},

		// Complex scenarios
		{
			name:      "mixed patterns - wildcard match",
			patterns:  []string{"text/html", "application/*", "*/xml"},
			mimeType:  "application/json",
			wantMatch: true,
		},
		{
			name:      "mixed patterns - subtype wildcard match",
			patterns:  []string{"text/html", "application/json", "*/xml"},
			mimeType:  "text/xml",
			wantMatch: true,
		},
		{
			name:      "vendor mime type",
			patterns:  []string{"application/vnd.api+json"},
			mimeType:  "application/vnd.api+json",
			wantMatch: true,
		},
		{
			name:      "vendor mime type with wildcard",
			patterns:  []string{"application/*"},
			mimeType:  "application/vnd.api+json",
			wantMatch: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matcher := NewMIMEMatcher(tt.patterns)
			got := matcher.Matches(tt.mimeType)
			assert.Equal(t, tt.wantMatch, got)
		})
	}
}

// Benchmark tests
func BenchmarkParseMIMEPattern(b *testing.B) {
	patterns := []string{
		"application/json",
		"text/html; charset=utf-8",
		"*/*",
		"text/*",
	}

	b.ResetTimer()
	for i := range b.N {
		parseMIMEPattern(patterns[i%len(patterns)])
	}
}

func BenchmarkNewMIMEMatcher(b *testing.B) {
	patterns := []string{
		"text/html",
		"application/json",
		"application/xml",
		"text/plain",
		"image/*",
	}

	b.ResetTimer()
	for b.Loop() {
		NewMIMEMatcher(patterns)
	}
}

func BenchmarkNewMIMEMatcher_Wildcard(b *testing.B) {
	patterns := []string{
		"text/html",
		"*/*",
		"application/json",
	}

	b.ResetTimer()
	for b.Loop() {
		NewMIMEMatcher(patterns)
	}
}

func BenchmarkMatches_Wildcard(b *testing.B) {
	matcher := NewMIMEMatcher([]string{"*/*"})
	mimeType := "application/json"

	b.ResetTimer()
	for b.Loop() {
		matcher.Matches(mimeType)
	}
}

func BenchmarkMatches_Exact(b *testing.B) {
	matcher := NewMIMEMatcher([]string{"application/json"})
	mimeType := "application/json"

	b.ResetTimer()
	for b.Loop() {
		matcher.Matches(mimeType)
	}
}

func BenchmarkMatches_TypeWildcard(b *testing.B) {
	matcher := NewMIMEMatcher([]string{"application/*"})
	mimeType := "application/json"

	b.ResetTimer()
	for b.Loop() {
		matcher.Matches(mimeType)
	}
}

func BenchmarkMatches_Multiple(b *testing.B) {
	matcher := NewMIMEMatcher([]string{
		"text/html",
		"text/plain",
		"application/json",
		"application/xml",
		"image/*",
	})
	mimeType := "application/json"

	b.ResetTimer()
	for b.Loop() {
		matcher.Matches(mimeType)
	}
}

func BenchmarkMatches_WithParameters(b *testing.B) {
	matcher := NewMIMEMatcher([]string{"text/html"})
	mimeType := "text/html; charset=utf-8"

	b.ResetTimer()
	for b.Loop() {
		matcher.Matches(mimeType)
	}
}

func TestMIMEMatcherWhitespaceBeforeParams(t *testing.T) {
	// optional whitespace before ";" is legal OWS per RFC 9110 5.6.6 and must
	// not stick to the subtype
	matcher := NewMIMEMatcher([]string{"application/json", "text/html ; charset=utf-8"})

	assert.True(t, matcher.Matches("application/json ; charset=utf-8"))
	assert.True(t, matcher.Matches("text/html"))
}
