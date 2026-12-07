package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"geoyuan.cn/ssh/internal/store"
)

var aiTestMenuLabels = []string{
	"🎯  开始测试 / 重新挑战",
	"🪙  兑换 Web token",
	"↩   返回主菜单",
}

func (m Model) updateAITest(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.aiTestMode == 1 {
		switch msg.String() {
		case "enter":
			token := m.redeemInput.Value()
			if len(token) < 8 {
				m.aiTestMsg = "token 格式不完整，请粘贴完整的 Web pass token。"
				return m, nil
			}
			return m.redeemAITestToken(token)
		case "esc":
			m.aiTestMode = 0
			m.aiTestMsg = ""
			m.redeemInput.Blur()
			return m, nil
		default:
			var cmd tea.Cmd
			m.redeemInput, cmd = m.redeemInput.Update(msg)
			return m, cmd
		}
	}

	switch msg.String() {
	case "up", "k", "left", "h":
		if m.aiTestSel > 0 {
			m.aiTestSel--
		}
	case "down", "j", "right", "l", "tab":
		if m.aiTestSel < len(aiTestMenuLabels)-1 {
			m.aiTestSel++
		}
	case "enter", " ":
		switch m.aiTestSel {
		case 0:
			m.phase = PhaseQuizLoading
			return m, m.startQuizCmd()
		case 1:
			ti := textinput.New()
			ti.Prompt = "> "
			ti.Placeholder = "粘贴 Web pass token"
			ti.CharLimit = 160
			ti.Focus()
			m.redeemInput = ti
			m.aiTestMode = 1
			m.aiTestMsg = ""
			return m, textinput.Blink
		case 2:
			m.phase = PhaseMenu
			m.aiTestMsg = ""
		}
	case "q":
		m.phase = PhaseMenu
		m.aiTestMsg = ""
	}
	return m, nil
}

func (m Model) redeemAITestToken(token string) (tea.Model, tea.Cmd) {
	if m.store == nil {
		m.aiTestMsg = "当前未连接账号服务，请稍后重试。"
		return m, nil
	}
	wp, err := m.store.GetWebPassByToken(token)
	if err != nil || wp == nil {
		m.aiTestMsg = "❌ token 无效或已过期，请在 diliy.cn 重新测试。"
		return m, nil
	}
	if !wp.Passed {
		m.aiTestMsg = fmt.Sprintf("⚠ 该 Web 测试未通过（%d/%d）。", wp.Score, wp.Total)
		return m, nil
	}

	_ = m.store.MarkWebPassUsed(token)
	if m.user != nil && m.user.Status != store.StatusApproved {
		_, _ = m.store.DB().Exec("UPDATE users SET status = ? WHERE id = ?", store.StatusApproved, m.user.ID)
		m.user.Status = store.StatusApproved
	}
	m.aiTestMode = 0
	m.redeemInput.Blur()
	m.aiTestMsg = fmt.Sprintf("🎉 团队准入已通过：Web 测试 %d/%d 已绑定 %s。", wp.Score, wp.Total, m.user.Username)
	return m, nil
}

func (m Model) viewAITest() string {
	var b strings.Builder
	b.WriteString(m.headerBar())

	var content strings.Builder
	content.WriteString("  " + lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true).
		Render("开发者团队准入测试"))
	content.WriteString("\n  " + styleHint.Render(
		"AI TEST 仅用于 Geoyuan 开发团队招募，不是申请或使用地理元的前置条件。"))
	content.WriteString("\n\n")

	status := "未参加"
	if m.user != nil && m.user.Status == store.StatusApproved {
		status = "已通过 · 团队成员"
	}
	content.WriteString(styleCard.Render(fmt.Sprintf("  当前身份  %s\n  团队状态  %s", m.user.Username, status)))
	content.WriteString("\n\n")

	if m.aiTestMode == 1 {
		content.WriteString("  " + lipgloss.NewStyle().Foreground(cNeonGold).Bold(true).
			Render("兑换 Web pass token"))
		content.WriteString("\n\n  " + m.redeemInput.View())
		content.WriteString("\n  " + styleHint.Render("Enter 兑换 · Esc 返回"))
	} else {
		for i, label := range aiTestMenuLabels {
			if i == m.aiTestSel {
				content.WriteString("  " + styleCursor.Render("> ") +
					lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true).Render(label) + "\n")
			} else {
				content.WriteString("    " + label + "\n")
			}
		}
	}
	if m.aiTestMsg != "" {
		content.WriteString("\n  " + lipgloss.NewStyle().Foreground(cNeonGreen).Render(m.aiTestMsg))
	}
	content.WriteString("\n")

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))
	b.WriteString(m.statusLine())
	return b.String()
}
