package memdistill

import (
	"fmt"
	"strings"

	"github.com/DamonZS/Jianmu/internal/sessions"
)

// idle are whole user turns with nothing to remember: greetings, thanks,
// goodbyes and "go on". Approvals ("好的", "ok", "嗯") are kept out, even
// beside a thanks: "好的，谢谢" can answer a question.
var idle = []string{
	"你好", "您好", "嗨", "哈喽", "在吗", "在不在",
	"谢谢", "谢谢你", "多谢", "感谢", "谢了", "辛苦了",
	"再见", "拜拜", "晚安", "早安", "早上好", "晚上好", "下午好",
	"hi", "hello", "hey", "thanks", "thankyou", "thx", "ty",
	"bye", "goodbye", "seeyou", "goodnight", "goodmorning", "haha",
	"继续", "继续吧", "接着", "接着来", "continue", "goon", "keepgoing",
}

func idleTurn(text string) bool {
	remaining := bare(text)
	matched := false
	for remaining != "" {
		word := idlePrefix(remaining, idle)
		if word == "" {
			return false
		}
		matched = true
		remaining = remaining[len(word):]
	}
	return matched
}

func idlePrefix(text string, words []string) string {
	longest := ""
	for _, word := range words {
		if len(word) > len(longest) && strings.HasPrefix(text, word) {
			longest = word
		}
	}
	return longest
}

const sameRun = 4

func sameLines(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	for start := 0; start < len(lines); {
		end := start + 1
		for end < len(lines) && lines[end] == lines[start] {
			end++
		}
		if count := end - start; count >= sameRun && strings.TrimSpace(lines[start]) != "" {
			out = append(out, lines[start], fmt.Sprintf("[… same line ×%d]", count))
		} else {
			out = append(out, lines[start:end]...)
		}
		start = end
	}
	return strings.Join(out, "\n")
}

// sameCode replaces a fenced block already seen from the same speaker.
func sameCode(text string, seen map[string]bool) string {
	lines := strings.Split(text, "\n")
	var out []string
	for line := 0; line < len(lines); line++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[line]), "```") {
			out = append(out, lines[line])
			continue
		}
		end := line + 1
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), "```") {
			end++
		}
		if end >= len(lines) {
			out = append(out, lines[line:]...)
			break
		}
		body := strings.TrimSpace(strings.Join(lines[line+1:end], "\n"))
		switch {
		case body == "":
			out = append(out, lines[line:end+1]...)
		case seen[body]:
			out = append(out, "[… same code as above]")
		default:
			seen[body] = true
			out = append(out, lines[line:end+1]...)
		}
		line = end
	}
	return strings.Join(out, "\n")
}

// filter returns the parts a request carries and the number of user text
// turns as said, before filtering. Text is cut before repeated code is
// folded, and folding is per speaker, so a block cut away or said by
// another speaker is never replaced by "same code as above".
func filter(parts []sessions.Part) ([]sessions.Part, int) {
	var out []sessions.Part
	seen := map[string]map[string]bool{}
	turns := 0
	for _, part := range parts {
		if part.Kind != "text" || part.Role != "user" && part.Role != "assistant" {
			continue
		}
		if part.Role == "user" {
			turns++
			if idleTurn(part.Text) {
				continue
			}
		}
		if seen[part.Role] == nil {
			seen[part.Role] = map[string]bool{}
		}
		limit := 4000
		if part.Role == "assistant" {
			limit = 1200
		}
		part.Text = sameCode(cut(sameLines(part.Text), limit), seen[part.Role])
		out = append(out, part)
	}
	return out, turns
}

// informative says a part has a user turn worth a request.
func informative(parts []sessions.Part) bool {
	for _, part := range parts {
		if part.Kind == "text" && part.Role == "user" && !idleTurn(part.Text) {
			return true
		}
	}
	return false
}
