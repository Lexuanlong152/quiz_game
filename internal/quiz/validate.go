package quiz

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxSetTitleLen    = 200
	maxDescriptionLen = 1000
	maxQuestionLen    = 500
	maxChoiceLen      = 200
	minChoices        = 2
	maxChoices        = 4
	minTimeLimit      = 5
	maxTimeLimit      = 120
	defaultTimeLimit  = 15
)

// cleanText cắt khoảng trắng hai đầu và kiểm tra độ dài (tính theo ký tự, không phải byte).
func cleanText(field, s string, minLen, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < minLen || n > maxLen {
		if minLen > 0 {
			return "", &ValidationError{field, fmt.Sprintf("must be between %d and %d characters", minLen, maxLen)}
		}
		return "", &ValidationError{field, fmt.Sprintf("must be at most %d characters", maxLen)}
	}
	return s, nil
}

func validateSet(s *Set) error {
	var err error
	if s.Title, err = cleanText("title", s.Title, 1, maxSetTitleLen); err != nil {
		return err
	}
	if s.Description, err = cleanText("description", s.Description, 0, maxDescriptionLen); err != nil {
		return err
	}
	return nil
}

func validateQuestion(q *Question) error {
	var err error
	if q.Text, err = cleanText("text", q.Text, 1, maxQuestionLen); err != nil {
		return err
	}

	if len(q.Choices) < minChoices || len(q.Choices) > maxChoices {
		return &ValidationError{"choices", fmt.Sprintf("must have between %d and %d items", minChoices, maxChoices)}
	}
	seen := make(map[string]bool, len(q.Choices))
	cleaned := make([]string, len(q.Choices))
	for i, c := range q.Choices {
		field := fmt.Sprintf("choices[%d]", i)
		if cleaned[i], err = cleanText(field, c, 1, maxChoiceLen); err != nil {
			return err
		}
		key := strings.ToLower(cleaned[i])
		if seen[key] {
			return &ValidationError{field, "duplicate choice"}
		}
		seen[key] = true
	}
	q.Choices = cleaned

	if q.Answer < 0 || q.Answer >= len(q.Choices) {
		return &ValidationError{"answer", fmt.Sprintf("must be an index between 0 and %d", len(q.Choices)-1)}
	}

	if q.TimeLimit == 0 {
		q.TimeLimit = defaultTimeLimit
	}
	if q.TimeLimit < minTimeLimit || q.TimeLimit > maxTimeLimit {
		return &ValidationError{"time_limit", fmt.Sprintf("must be between %d and %d seconds", minTimeLimit, maxTimeLimit)}
	}
	return nil
}
