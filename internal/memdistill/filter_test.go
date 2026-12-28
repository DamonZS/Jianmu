package memdistill

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/sessions"
)

// Greetings, thanks and "go on" are left out; short instructions, "no",
// corrections and approvals stay whole. Repeated lines and code fold.
func TestFilterDropsOnlyNoise(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("s", time.Hour, "把发布脚本改成 make ship，别再用旧的 deploy.sh 了")
	block := "```go\nfunc deploy() error {\n\treturn run(\"make\", \"ship\")\n}\n```"
	log := "FAIL TestFoo\nError: timeout after 120s\n" + strings.Repeat("warning: deprecated v1 API\n", 12)
	sb.add("s",
		sessions.Part{Role: "user", Kind: "text", Text: "你好"},
		sessions.Part{Role: "assistant", Kind: "text", Text: "你好，要做什么？"},
		sessions.Part{Role: "user", Kind: "text", Text: "谢谢，辛苦了"},
		sessions.Part{Role: "user", Kind: "text", Text: "继续"},
		sessions.Part{Role: "user", Kind: "text", Text: "好的"},
		sessions.Part{Role: "user", Kind: "text", Text: "好的，谢谢"},
		sessions.Part{Role: "user", Kind: "text", Text: "不用了，先别改"},
		sessions.Part{Role: "user", Kind: "text", Text: log},
		sessions.Part{Role: "assistant", Kind: "text", Text: "先这样：\n" + block},
		sessions.Part{Role: "assistant", Kind: "text", Text: "再说一次：\n" + block},
		sessions.Part{Role: "user", Kind: "text", Text: "不对，是 pnpm 不是 npm"},
		sessions.Part{Role: "user", Kind: "text", Text: "不要动 internal/gui 下的文件"},
	)
	var sent string
	sb.reply = func(user string) (string, error) {
		sent = user
		return `[{"text":"发布脚本固定用 make ship","kind":"rule","scope":"project","quote":"别再用旧的 deploy.sh 了"}]`, nil
	}
	if res, err := Run(context.Background(), "a/m", sb.complete); err != nil || res.Read != 1 || res.Added != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	_, conv, _ := strings.Cut(sent, "Conversation:\n\n")
	for _, w := range []string{
		"User: 把发布脚本改成 make ship，别再用旧的 deploy.sh 了",
		"User: 好的\n",
		"User: 好的，谢谢\n",
		"User: 不用了，先别改\n",
		"User: 不对，是 pnpm 不是 npm",
		"User: 不要动 internal/gui 下的文件",
		"User: FAIL TestFoo",
		"Error: timeout after 120s",
		"[… same line ×12]",
		"[… same code as above]",
	} {
		if !strings.Contains(conv, w) {
			t.Errorf("not sent: %q\n%s", w, conv)
		}
	}
	for _, w := range []string{"User: 你好", "User: 谢谢", "User: 继续"} {
		if strings.Contains(conv, w) {
			t.Errorf("noise sent: %q\n%s", w, conv)
		}
	}
	if n := strings.Count(conv, "warning: deprecated v1 API"); n != 1 {
		t.Errorf("repeated log line sent %d times:\n%s", n, conv)
	}
	if n := strings.Count(conv, "func deploy() error"); n != 1 {
		t.Errorf("repeated code block sent %d times:\n%s", n, conv)
	}
}

// A session whose new turns say only hello, thanks or "go on" costs no
// request; its mark and cursor still move on, and a later instruction is
// sent incrementally on its own.
func TestIdleTurnsCostNoRequest(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("greet", time.Hour, "你好", "谢谢")
	sb.session("real", time.Hour, "用 pnpm，别用 npm", "还有别改测试")
	var sent []string
	complete := func(_ context.Context, _, _, _, user string) (string, error) {
		sent = append(sent, user)
		return "[]", nil
	}
	if res, err := Run(context.Background(), "a/m", complete); err != nil || res.Read != 1 || len(sent) != 1 {
		t.Fatalf("%+v %v %d", res, err, len(sent))
	}
	if !strings.Contains(sent[0], "User: 用 pnpm，别用 npm") || strings.Contains(sent[0], "greet") {
		t.Fatalf("asked about %q", sent[0])
	}
	st, _ := Load()
	if !st.Done["codex/greet"].Equal(sb.list[0].Last) || st.Cursors["codex/greet"].Turns != 2 {
		t.Fatalf("the idle session isn't marked read: %+v %+v", st.Done, st.Cursors)
	}
	sb.at = sb.at.Add(time.Hour)
	sb.list[0].Last = sb.at.Add(-40 * time.Minute)
	sb.add("greet",
		sessions.Part{Role: "user", Kind: "text", Text: "以后都用 pnpm"},
		sessions.Part{Role: "assistant", Kind: "text", Text: "好。"})
	sent = nil
	if res, err := Run(context.Background(), "a/m", complete); err != nil || res.Read != 1 || len(sent) != 1 {
		t.Fatalf("%+v %v %d", res, err, len(sent))
	}
	if !strings.Contains(sent[0], "User: 以后都用 pnpm") || strings.Contains(sent[0], "User: 你好") || strings.Contains(sent[0], "User: 谢谢") {
		t.Fatalf("sent %q", sent[0])
	}
	if st, _ := Load(); st.Cursors["codex/greet"].Turns != 3 {
		t.Fatalf("cursor after the read: %+v", st.Cursors)
	}
}

// What the cursor already read is context only: a new thanks alone costs
// no request, still advances the cursor, and "好的，谢谢" is kept because
// it can be an approval.
func TestIdleAfterCursorCostsNoRequest(t *testing.T) {
	sb := newSandbox(t)
	on(t, "")
	sb.session("chat", time.Hour, "发布用 make ship", "别再调用旧的 deploy.sh")
	var sent []string
	complete := func(_ context.Context, _, _, _, user string) (string, error) {
		sent = append(sent, user)
		return "[]", nil
	}
	if res, err := Run(context.Background(), "a/m", complete); err != nil || res.Read != 1 || len(sent) != 1 {
		t.Fatalf("%+v %v %q", res, err, sent)
	}
	sb.at = sb.at.Add(time.Hour)
	sb.list[0].Last = sb.at.Add(-40 * time.Minute)
	sb.add("chat",
		sessions.Part{Role: "user", Kind: "text", Text: "谢谢"},
		sessions.Part{Role: "assistant", Kind: "text", Text: "不客气。"})
	if res, err := Run(context.Background(), "a/m", complete); err != nil || res.Read != 0 || len(sent) != 1 {
		t.Fatalf("thanks triggered a request: %+v %v", res, err)
	}
	if st, _ := Load(); st.Cursors["codex/chat"].Turns != 3 {
		t.Fatalf("cursor not advanced: %+v", st.Cursors)
	}
	sb.at = sb.at.Add(time.Hour)
	sb.list[0].Last = sb.at.Add(-40 * time.Minute)
	sb.add("chat",
		sessions.Part{Role: "user", Kind: "text", Text: "好的，谢谢"},
		sessions.Part{Role: "assistant", Kind: "text", Text: "已记录。"})
	if res, err := Run(context.Background(), "a/m", complete); err != nil || res.Read != 1 || len(sent) != 2 {
		t.Fatalf("approval dropped: %+v %v", res, err)
	}
	if !strings.Contains(sent[1], "User: 好的，谢谢") || strings.Contains(sent[1], "User: 发布用 make ship") {
		t.Fatalf("not incremental: %q", sent[1])
	}
}

// A code block cut out of a long message is not remembered as sent: the
// later copy stays instead of being called "same code as above".
func TestFilterKeepsCodeWhoseFirstCopyWasCut(t *testing.T) {
	block := "```go\nfunc deploy() error {\n\treturn run(\"make\", \"ship\")\n}\n```"
	parts := []sessions.Part{
		{Role: "assistant", Kind: "text", Text: strings.Repeat("长", 1300) + "\n" + block},
		{Role: "user", Kind: "text", Text: "再看一次这段"},
		{Role: "assistant", Kind: "text", Text: "这是要改的：\n" + block},
	}
	sent, turns := transcript(sessions.Transcript{Parts: parts})
	if turns != 1 {
		t.Fatalf("turns = %d", turns)
	}
	if !strings.Contains(sent, "func deploy() error") || strings.Contains(sent, "[… same code as above]") {
		t.Fatalf("code lost:\n%s", sent)
	}
}

// Folding is per speaker: the user pasting the assistant's block is kept.
func TestFilterFoldsCodeOnlyForTheSameSpeaker(t *testing.T) {
	block := "```go\nfunc deploy() error {\n\treturn run(\"make\", \"ship\")\n}\n```"
	parts := []sessions.Part{
		{Role: "assistant", Kind: "text", Text: "先这样：\n" + block},
		{Role: "user", Kind: "text", Text: "这段会报错：\n" + block},
		{Role: "assistant", Kind: "text", Text: "再说一次：\n" + block},
	}
	sent, turns := transcript(sessions.Transcript{Parts: parts})
	if turns != 1 {
		t.Fatalf("turns = %d", turns)
	}
	if n := strings.Count(sent, "func deploy() error"); n != 2 {
		t.Fatalf("code sent %d times, want 2:\n%s", n, sent)
	}
	if !strings.Contains(sent, "User: 这段会报错：\n```go") {
		t.Fatalf("user's code folded:\n%s", sent)
	}
	if n := strings.Count(sent, "[… same code as above]"); n != 1 {
		t.Fatalf("folded %d blocks, want 1:\n%s", n, sent)
	}
}

// On fixed input the real transcript filter keeps the middle instruction,
// folds the repeated log and code, and stays within budget.
func TestFilteredRequestFitsBudgetAndKeepsTheMiddle(t *testing.T) {
	const key = "发布前必须先跑 make test-fast，别再跑全量 go test ./... 了"
	block := "```go\nfunc deploy() error {\n\treturn run(\"make\", \"ship\")\n}\n```"
	reply := strings.Repeat("warning: deprecated v1 API\n", 30) + "done\n" + block
	parts := []sessions.Part{
		{Role: "user", Kind: "text", Text: "早上好"},
		{Role: "assistant", Kind: "text", Text: "早上好。今天要做什么？"},
	}
	for i := range 30 {
		if i == 10 {
			parts = append(parts,
				sessions.Part{Role: "user", Kind: "text", Text: key},
				sessions.Part{Role: "assistant", Kind: "text", Text: "明白，记住了。"})
		}
		parts = append(parts,
			sessions.Part{Role: "user", Kind: "text", Text: fmt.Sprintf("第 %d 步：再试一次", i)},
			sessions.Part{Role: "assistant", Kind: "text", Text: reply})
	}
	sent, turns := transcript(sessions.Transcript{Parts: parts})
	if turns != 32 {
		t.Fatalf("turns = %d", turns)
	}
	if len(sent) > budget || strings.Contains(sent, "\n\n[…]\n\n") {
		t.Fatalf("still cut: %d bytes", len(sent))
	}
	for _, w := range []string{
		key,
		"User: 第 0 步：再试一次",
		"User: 第 29 步：再试一次",
		"warning: deprecated v1 API",
		"[… same line ×30]",
		"[… same code as above]",
		"func deploy() error",
	} {
		if !strings.Contains(sent, w) {
			t.Errorf("not sent: %q", w)
		}
	}
	if strings.Contains(sent, "User: 早上好") {
		t.Error("greeting sent")
	}
	if n := strings.Count(sent, "func deploy() error"); n != 1 {
		t.Errorf("the same code block sent %d times", n)
	}
	if n := strings.Count(sent, "[… same line ×30]"); n != 30 {
		t.Errorf("%d runs of a repeated line folded, want 30", n)
	}
}
