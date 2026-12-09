package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestKeys_CompleteAudit — 全按键审计：每个 Phase × 关键按键
// 验证 phase 变化是否符合预期
func TestKeys_CompleteAudit(t *testing.T) {
	tests := []struct {
		name      string
		initial   Phase
		key       string
		wantPhase Phase
	}{
		// ═══ 顶层页面：Esc → QuitConfirm（防误退出整个程序）═══
		{"Register Esc→QuitConfirm", PhaseRegister, "esc", PhaseQuitConfirm},
		{"QuizLoading Esc→QuitConfirm", PhaseQuizLoading, "esc", PhaseQuitConfirm},
		{"Welcome Esc→QuitConfirm", PhaseWelcome, "esc", PhaseQuitConfirm},
		{"Retry Esc→QuitConfirm", PhaseRetry, "esc", PhaseQuitConfirm},
		{"Menu Esc→QuitConfirm", PhaseMenu, "esc", PhaseQuitConfirm},
		{"Menu q→QuitConfirm", PhaseMenu, "q", PhaseQuitConfirm},

		// ═══ 答题中：Esc → 放弃回 Menu（不弹 QuitConfirm）═══
		{"Quiz Esc→放弃回 Menu", PhaseQuiz, "esc", PhaseMenu},
		{"Quiz q→放弃回 Menu", PhaseQuiz, "q", PhaseMenu},
		{"Quiz Backspace→放弃回 Menu", PhaseQuiz, "backspace", PhaseMenu},

		// ═══ 结果/解析页：Esc → 回到上一级 ═══
		{"Result Esc→Menu", PhaseResult, "esc", PhaseMenu},
		{"Result Backspace→Menu", PhaseResult, "backspace", PhaseMenu},
		{"Review Esc→Result", PhaseReview, "esc", PhaseResult},
		{"Review q→Result", PhaseReview, "q", PhaseResult},
		{"Review Backspace→Result", PhaseReview, "backspace", PhaseResult},

		// ═══ 子页面：Esc → 返回上级 ═══
		{"MyCards Esc→Menu", PhaseMyCards, "esc", PhaseMenu},
		{"MyCards q→Menu", PhaseMyCards, "q", PhaseMenu},
		{"Market Esc→Menu", PhaseMarket, "esc", PhaseMenu},
		{"Market q→Menu", PhaseMarket, "q", PhaseMenu},
		{"ListCard Esc→MyCards", PhaseListCard, "esc", PhaseMyCards},
		{"ListCard q→MyCards", PhaseListCard, "q", PhaseMyCards},
		{"ListCard Backspace→MyCards", PhaseListCard, "backspace", PhaseMyCards},
		{"CardDetail Esc→回到来源", PhaseCardDetail, "esc", PhaseMenu}, // 默认 cardDetailFrom=Menu
		{"Discover Esc→Menu", PhaseDiscover, "esc", PhaseMenu},
		{"Mint Esc→Menu", PhaseMintCard, "esc", PhaseMenu},

		// ═══ Chat：Esc 先清空输入框 → 再 Esc 退出 ═══
		// Chat 需要先 SetValue("") 再测第二个 Esc——这里只测空输入框退出
		{"Chat(空) Esc→Menu", PhaseChat, "esc", PhaseMenu},

		// ═══ QuitConfirm ═══
		{"QuitConfirm(n=0) n→取消回 prevPhase(0)", PhaseQuitConfirm, "n", PhaseRegister},
		{"QuitConfirm(n=0) Esc→取消回 prevPhase(0)", PhaseQuitConfirm, "esc", PhaseRegister},

		// ═══ Help ═══
		{"任何 Phase ? → Help", PhaseMenu, "?", PhaseHelp},
		{"任何 Phase / → Help", PhaseRegister, "/", PhaseHelp},

		// ═══ Retry 导航（不崩就行） ═══
		{"Retry k 不崩", PhaseRetry, "k", PhaseRetry},
		{"Retry l 不崩", PhaseRetry, "l", PhaseRetry},

		// ═══ Quiz Loading 忽略其他键 ═══
		{"QuizLoading j 忽略", PhaseQuizLoading, "j", PhaseQuizLoading},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{phase: tt.initial}
			if tt.initial == PhaseCardDetail {
				m.cardDetailFrom = PhaseMenu // Esc 从 Menu 进入的 CardDetail 回 Menu
			}
			msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tt.key)}
			switch tt.key {
			case "esc":
				msg = tea.KeyMsg{Type: tea.KeyEscape}
			case "backspace":
				msg = tea.KeyMsg{Type: tea.KeyBackspace}
			case "enter":
				msg = tea.KeyMsg{Type: tea.KeyEnter}
			}
			got, _ := m.handleKey(msg)
			gotM := got.(Model)

			if gotM.phase != tt.wantPhase {
				t.Errorf("FAIL: %s\n  key=%q from phase=%v\n  got phase=%v, want phase=%v",
					tt.name, tt.key, tt.initial, gotM.phase, tt.wantPhase)
			}
		})
	}
}

// TestKeys_QuitConfirm_prevPhase — 测试顶层 Esc → QuitConfirm 后 prevPhase 是否正确保存
func TestKeys_QuitConfirm_prevPhase(t *testing.T) {
	// 只有这些 phase 走全局 Esc → QuitConfirm 拦截
	topPhases := []Phase{
		PhaseRegister, PhaseQuizLoading,
		PhaseWelcome, PhaseRetry, PhaseMenu,
	}
	for _, p := range topPhases {
		m := Model{phase: p}
		msg := tea.KeyMsg{Type: tea.KeyEscape}
		got, _ := m.handleKey(msg)
		gotM := got.(Model)
		if gotM.phase != PhaseQuitConfirm {
			t.Errorf("Top phase %v Esc should go QuitConfirm, got %v", p, gotM.phase)
		}
		if gotM.prevPhase != p {
			t.Errorf("Top phase %v Esc should save prevPhase=%v, got %v", p, p, gotM.prevPhase)
		}

		// QuitConfirm Esc 应该回到 prevPhase
		m2 := Model{phase: PhaseQuitConfirm, prevPhase: p}
		got2, _ := m2.updateQuitConfirm(tea.KeyMsg{Type: tea.KeyEscape})
		got2M := got2.(Model)
		if got2M.phase != p {
			t.Errorf("QuitConfirm Esc should restore prevPhase=%v, got %v", p, got2M.phase)
		}
	}
}
