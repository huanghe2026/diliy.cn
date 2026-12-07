package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"geoyuan.cn/ssh/internal/store"
)

func (m Model) viewIdentity() string {
	var b strings.Builder
	b.WriteString(m.headerBar())

	fp := m.fp
	if len(fp) > 23 {
		fp = fp[:23] + "…"
	}
	wallet := m.userWalletAddr()
	if wallet == "" {
		wallet = "未连接 · 进入铸造流程时可生成或绑定钱包"
	}
	team := "未参加开发者 AI TEST"
	if m.user != nil && m.user.Status == store.StatusApproved {
		team = "已通过 · 开发者团队成员"
	}
	username := ""
	if m.user != nil {
		username = m.user.Username
	}

	content := fmt.Sprintf(
		"  GEOYUAN ID  %s\n  SSH 指纹    %s\n  钱包        %s\n  团队状态    %s\n\n  更换 ID：生成新的 SSH 密钥后重新连接，即可获得新 ID。\n  原账号和卡片不会被删除。\n\n  ssh-keygen -t ed25519 -f ~/.ssh/geoyuan_new\n  ssh -i ~/.ssh/geoyuan_new diliy.cn",
		username, fp, wallet, team,
	)
	var body strings.Builder
	body.WriteString("  " + lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true).Render("身份与连接"))
	body.WriteString("\n\n")
	body.WriteString(content)
	body.WriteString("\n")
	body.WriteString(styleHint.Render("Enter / Esc / q 返回主菜单"))

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(body.String()))
	b.WriteString(m.statusLine())
	return b.String()
}
