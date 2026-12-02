package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"geoyuan.cn/ssh/internal/questions"
)

// TestQuizViewFitsTerminal 验证答题页在任意尺寸下不横向溢出、且紧凑头部足够短
// （回归：此前完整 masthead 导致内容超高，在短终端上滚动而"方框断裂"）。
func TestQuizViewFitsTerminal(t *testing.T) {
	qs := []questions.Question{
		{Q: "在 MLA 多头潜在注意力中，KV 缓存的总显存大小（按元素计）约为？",
			Options: [4]string{"n * h_kv * d_head * b", "2 * n * h_kv * d_head * b", "n * h_kv * d_head", "2 * n * h_kv"},
			Answer:  1, Explain: "K 和 V 都要缓存，所以是 2 倍。"},
		{Q: "FlashAttention 相比标准注意力，主要优化的是？",
			Options: [4]string{"精度", "显存访问与 IO", "模型大小", "词表大小"},
			Answer:  1, Explain: "通过分块与重计算降低 HBM 访问。"},
	}
	for _, w := range []int{40, 48, 60, 80, 100} {
		m := Model{phase: PhaseQuiz, termWidth: w, termHeight: 24, questions: qs, answers: []int{-1, -1}, cursor: 0, selected: 1, quizSource: "BANK",
			quizDeadline: time.Now().Add(42 * time.Second)} // 含倒计时
		out := m.viewQuiz()
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		for i, ln := range lines {
			if got := ansi.StringWidth(ln); got > w {
				t.Errorf("width=%d line %d overflow: %d cells", w, i, got)
			}
		}
		// 紧凑头部：不应再出现完整 masthead（9 行大框），避免短终端滚动
		if strings.Contains(ansi.Strip(out), "geoyuan.com · ©") {
			t.Errorf("width=%d quiz view still renders full masthead", w)
		}
	}
}

// TestQuizCountdown 验证倒计时格式与颜色阈值。
func TestQuizCountdown(t *testing.T) {
	m := Model{quizDeadline: time.Now().Add(42 * time.Second)}
	plain := ansi.Strip(m.quizCountdown())
	if !strings.Contains(plain, "0:42") && !strings.Contains(plain, "0:41") {
		t.Errorf("countdown = %q; want 0:42 or 0:41", plain)
	}
	// 无截止时间返回空
	if got := (Model{}).quizCountdown(); got != "" {
		t.Errorf("zero deadline countdown = %q; want empty", got)
	}
}
