package httpx

import "strings"

type mimePattern struct {
	mainType   string
	subType    string
	isWildcard bool // true if */*
}

// MIMEMatcher contains pre-parsed patterns
type MIMEMatcher struct {
	patterns []mimePattern
}

// NewMIMEMatcher creates a new matcher from an array of patterns
func NewMIMEMatcher(patterns []string) *MIMEMatcher {
	matcher := &MIMEMatcher{
		patterns: make([]mimePattern, 0, len(patterns)),
	}

	// Parse all patterns in a single loop
	for _, pattern := range patterns {
		if parsed := parseMIMEPattern(pattern); parsed != nil {
			// If we find */* wildcard, return early with just that pattern
			if parsed.isWildcard {
				return &MIMEMatcher{
					patterns: []mimePattern{*parsed},
				}
			}

			matcher.patterns = append(matcher.patterns, *parsed)
		}
	}

	return matcher
}

// parseMIMEPattern parses a single pattern
func parseMIMEPattern(pattern string) *mimePattern {
	// Remove parameters if any (charset, etc.); trim after cutting so optional
	// whitespace before ";" (legal OWS) does not stick to the subtype.
	pattern, _, _ = strings.Cut(pattern, ";")
	pattern = strings.TrimSpace(strings.ToLower(pattern))

	parts := strings.SplitN(pattern, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil
	}

	return &mimePattern{
		mainType:   parts[0],
		subType:    parts[1],
		isWildcard: parts[0] == "*" && parts[1] == "*",
	}
}

// Matches checks if the MIME type matches at least one pattern
func (m *MIMEMatcher) Matches(mimeType string) bool {
	// Fast path for */*
	if len(m.patterns) == 1 && m.patterns[0].isWildcard {
		return true
	}

	// Remove parameters if any (charset, etc.); trim after cutting so optional
	// whitespace before ";" (legal OWS) does not stick to the subtype.
	mimeType, _, _ = strings.Cut(mimeType, ";")
	mimeType = strings.TrimSpace(strings.ToLower(mimeType))

	parts := strings.SplitN(mimeType, "/", 2)
	if len(parts) != 2 {
		return false
	}

	typeMain, typeSub := parts[0], parts[1]

	for _, pattern := range m.patterns {
		// */* matches everything
		if pattern.isWildcard {
			return true
		}

		// type/* or */* pattern
		if pattern.subType == "*" && (pattern.mainType == "*" || pattern.mainType == typeMain) {
			return true
		}

		// */subtype pattern
		if pattern.mainType == "*" && pattern.subType == typeSub {
			return true
		}

		// Exact match
		if pattern.mainType == typeMain && pattern.subType == typeSub {
			return true
		}
	}

	return false
}
