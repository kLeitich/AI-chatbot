package main

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Documented residual risk: Patient names (e.g. "Jane Wanjiku") are intentionally
// NOT masked by piimask because the LLM relies on extracting patient_name slots from
// natural language conversation. To mitigate third-party data retention risk:
//   - LLM_PII_MASKING defaults to true and is strictly required in production.
//   - The Groq account MUST be configured with Zero Data Retention (ZDR) enabled and
//     a signed Data Processing Agreement (DPA) in place before handling patient data.
var (
	piiEmailRegex      = regexp.MustCompile(`(?i)\b[A-Z0-9._%+\-]+@[A-Z0-9.\-]+\.[A-Z]{2,}\b`)
	piiPhoneIntlKenya  = regexp.MustCompile(`(?:\+?254[\s\-]*[17]\d(?:[\s\-]?\d){7})`)
	piiPhoneLocalKenya = regexp.MustCompile(`\b0[17]\d(?:[\s\-]?\d){7}\b`)
	piiPhoneE164       = regexp.MustCompile(`\+\d{1,3}(?:[\s\-]?\d){6,12}\b`)
	piiLabeledID       = regexp.MustCompile(`(?i)\b(?:national\s+id|id\s*(?:number|no\.?|#)|huduma\s*(?:no\.?|number)?|passport\s*(?:no\.?|number)?)\s*[:#\-]?\s*([A-Z0-9]{6,12})\b`)
	piiStandaloneID    = regexp.MustCompile(`\b\d{7,9}\b`)
)

// PIIMasker performs bidirectional, session-scoped masking and unmasking of patient PII
// (Kenyan & E.164 phone numbers, email addresses, and national-ID-like numbers) in memory.
type PIIMasker struct {
	mu           sync.Mutex
	phoneSeq     int
	emailSeq     int
	idSeq        int
	valToToken   map[string]string
	tokenToVal   map[string]string
}

func NewPIIMasker() *PIIMasker {
	return &PIIMasker{
		valToToken: make(map[string]string),
		tokenToVal: make(map[string]string),
	}
}

var (
	sessionPIIMaskersMu sync.Mutex
	sessionPIIMaskers   = map[string]*PIIMasker{}
)

func getSessionPIIMasker(sessionID string) *PIIMasker {
	key := strings.TrimSpace(sessionID)
	if key == "" {
		return NewPIIMasker()
	}
	sessionPIIMaskersMu.Lock()
	defer sessionPIIMaskersMu.Unlock()
	if m, exists := sessionPIIMaskers[key]; exists {
		return m
	}
	if len(sessionPIIMaskers) >= 2000 {
		// Evict arbitrarily when cache reaches cap to bound memory footprint
		for k := range sessionPIIMaskers {
			delete(sessionPIIMaskers, k)
			break
		}
	}
	m := NewPIIMasker()
	sessionPIIMaskers[key] = m
	return m
}

func clearSessionPIIMasker(sessionID string) {
	sessionPIIMaskersMu.Lock()
	delete(sessionPIIMaskers, strings.TrimSpace(sessionID))
	sessionPIIMaskersMu.Unlock()
}

func isLLMPIIMaskingEnabled() bool {
	if !isDevelopmentEnv() && !isSecretsDevFallbackAllowed() {
		return true
	}
	raw := strings.TrimSpace(os.Getenv("LLM_PII_MASKING"))
	if raw == "" {
		return true
	}
	return !strings.EqualFold(raw, "false") && raw != "0"
}

func (m *PIIMasker) tokenFor(category string, original string) string {
	norm := strings.TrimSpace(original)
	if norm == "" {
		return original
	}
	if tok, ok := m.valToToken[norm]; ok {
		return tok
	}
	var tok string
	switch category {
	case "EMAIL":
		m.emailSeq++
		tok = "[EMAIL_" + strconv.Itoa(m.emailSeq) + "]"
	case "PHONE":
		m.phoneSeq++
		tok = "[PHONE_" + strconv.Itoa(m.phoneSeq) + "]"
	case "NATIONAL_ID":
		m.idSeq++
		tok = "[NATIONAL_ID_" + strconv.Itoa(m.idSeq) + "]"
	default:
		tok = "[PII_REDACTED]"
	}
	m.valToToken[norm] = tok
	m.tokenToVal[tok] = norm
	return tok
}

// RegisterKnown records an out-of-band identifier (such as session phone number)
// under a deterministic session placeholder so occurrences or tool args stay consistent.
func (m *PIIMasker) RegisterKnown(category, value string) string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tokenFor(category, value)
}

// Mask replaces email addresses, Kenyan/E.164 phone numbers, and national IDs with placeholders.
// Patient names are preserved intentionally for slot extraction.
func (m *PIIMasker) Mask(input string) string {
	if m == nil || input == "" {
		return input
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	out := piiEmailRegex.ReplaceAllStringFunc(input, func(match string) string {
		return m.tokenFor("EMAIL", match)
	})

	// Replace labeled IDs first before phone patterns could misread 8-digit numbers
	out = piiLabeledID.ReplaceAllStringFunc(out, func(fullMatch string) string {
		sub := piiLabeledID.FindStringSubmatchIndex(fullMatch)
		if len(sub) < 4 {
			return fullMatch
		}
		idStart, idEnd := sub[2], sub[3]
		idVal := fullMatch[idStart:idEnd]
		return fullMatch[:idStart] + m.tokenFor("NATIONAL_ID", idVal) + fullMatch[idEnd:]
	})

	out = piiPhoneIntlKenya.ReplaceAllStringFunc(out, func(match string) string {
		return m.tokenFor("PHONE", match)
	})

	out = piiPhoneLocalKenya.ReplaceAllStringFunc(out, func(match string) string {
		return m.tokenFor("PHONE", match)
	})

	out = piiPhoneE164.ReplaceAllStringFunc(out, func(match string) string {
		return m.tokenFor("PHONE", match)
	})

	// Replace standalone 7-9 digit national-ID-like numbers (avoiding already replaced tokens & dates)
	out = piiStandaloneID.ReplaceAllStringFunc(out, func(match string) string {
		return m.tokenFor("NATIONAL_ID", match)
	})

	return out
}

// Unmask restores any placeholders present in output back to original session values server-side.
func (m *PIIMasker) Unmask(output string) string {
	if m == nil || output == "" {
		return output
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.tokenToVal) == 0 {
		return output
	}
	tokens := make([]string, 0, len(m.tokenToVal))
	for tok := range m.tokenToVal {
		tokens = append(tokens, tok)
	}
	// Replace longest tokens first to avoid partial prefix overlap (e.g. _1 vs _10)
	sort.Slice(tokens, func(i, j int) bool {
		return len(tokens[i]) > len(tokens[j])
	})

	res := output
	for _, tok := range tokens {
		res = strings.ReplaceAll(res, tok, m.tokenToVal[tok])
	}
	return res
}

func validateLLMPIIConfig(appEnv string) error {
	if !strings.EqualFold(appEnv, "development") {
		raw := strings.TrimSpace(os.Getenv("LLM_PII_MASKING"))
		if strings.EqualFold(raw, "false") || raw == "0" {
			return errorsNewLLMPIIRequiredInProd()
		}
	}
	return nil
}

func errorsNewLLMPIIRequiredInProd() error {
	return &AppError{
		StatusCode: 500,
		Code:       ErrCodeServerError,
		Message:    "LLM_PII_MASKING must be enabled (true) in non-development environments",
	}
}
