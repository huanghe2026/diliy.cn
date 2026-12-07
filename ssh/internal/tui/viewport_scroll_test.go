package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"geoyuan.cn/ssh/internal/chat"
	"geoyuan.cn/ssh/internal/store"
)

// 视口裁剪核心约束：任何帧 ≤ termHeight，header 永远在 row 0，
// 滚动时仍不溢出，避免 AltScreen 滚屏 → 差分重绘错位 → 残影。
func TestViewportAnyFrameNeverOverflows(t *testing.T) {
	sizes := []struct{ w, h int }{
		{35, 24}, {80, 24}, {100, 30}, {140, 30}, {140, 40}, {200, 50},
	}
	phases := []Phase{PhaseWelcome, PhaseMenu, PhaseAITest, PhaseIdentity,
		PhaseRetry, PhaseMyCards, PhaseMarket, PhaseDiscover, PhaseChat}
	for _, sz := range sizes {
		for _, phase := range phases {
			m := Model{
				phase:      phase,
				termWidth:  sz.w,
				termHeight: sz.h,
				user:       &store.User{Username: "samhuang", Status: "approved"},
			}
			// 部分 phase 需要额外状态避免空指针
			switch phase {
			case PhaseRetry:
				m.retrySel = 1
			case PhaseChat:
				m.chatLog = []chat.Message{
					{User: "a", Content: "hello"},
					{User: "b", Content: "world"},
					{User: "c", Content: "line3"},
				}
			}
			view := m.View()
			plain := ansi.Strip(view)
			lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
			if len(lines) > sz.h {
				t.Errorf("%v @ %dx%d: %d lines > %d", phase, sz.w, sz.h, len(lines), sz.h)
			}
			// 末尾换行不能让终端多滚一行
			if strings.HasSuffix(view, "\n") {
				t.Errorf("%v @ %dx%d: View ends with newline", phase, sz.w, sz.h)
			}
		}
	}
}

// header 永远在 row 0：第一行非 ANSI 清除内容应包含 Rainbow header 或 logo 的第一个方块。
func TestHeaderAlwaysAtRowZero(t *testing.T) {
	for _, phase := range []Phase{PhaseWelcome, PhaseMenu, PhaseAITest, PhaseIdentity, PhaseRetry} {
		m := Model{
			phase:      phase,
			termWidth:  100,
			termHeight: 30,
			user:       &store.User{Username: "gy-abc", Status: "pending"},
		}
		if phase == PhaseRetry {
			m.retrySel = 1
		}
		view := m.View()
		plain := ansi.Strip(view)
		firstLine := strings.SplitN(plain, "\n", 2)[0]
		if strings.TrimSpace(firstLine) == "" {
			t.Errorf("%v: first line is blank; header is not at row 0", phase)
		}
		// Rainbow header bar 或 big logo 的第一行
		if !strings.Contains(firstLine, "█") && !strings.Contains(firstLine, "■") {
			t.Errorf("%v: row 0=%q, want Rainbow header or logo block", phase, firstLine)
		}
	}
}

// 滚动驱动：bodyScrollTop 能被滚轮和方向键改变，保持帧高不变。
func TestBodyScrollTopDrivesViewport(t *testing.T) {
	m := Model{
		phase:      PhaseMenu,
		termWidth:  100,
		termHeight: 15, // 故意设很小，强制触发滚动
		user:       &store.User{Username: "gy-test", Status: "pending"},
	}
	// 方向键下 +3，预期 bodyScrollTop 增加
	updated, _ := m.handleMouse(tea.MouseMsg{Type: tea.MouseWheelDown})
	mm := updated.(Model)
	if mm.bodyScrollTop != 1 {
		t.Fatalf("wheel down bodyScrollTop=%d, want 1", mm.bodyScrollTop)
	}
	// 再下 5 次应到达上限
	for i := 0; i < 5; i++ {
		m2, _ := mm.handleMouse(tea.MouseMsg{Type: tea.MouseWheelDown})
		mm = m2.(Model)
	}
	view := mm.View()
	plain := ansi.Strip(view)
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	if len(lines) > 15 {
		t.Fatalf("scrolled frame has %d lines > 15", len(lines))
	}
	// 滚轮上归零
	for i := 0; i < 20; i++ {
		m2, _ := mm.handleMouse(tea.MouseMsg{Type: tea.MouseWheelUp})
		mm = m2.(Model)
	}
	if mm.bodyScrollTop != 0 {
		t.Fatalf("wheel up clamped to %d, want 0", mm.bodyScrollTop)
	}
}

// 页码和 Home/End 也能驱动大跳跃。
func TestPageScrollDrivesBigJumps(t *testing.T) {
	m := Model{
		phase:      PhaseMenu,
		termWidth:  80,
		termHeight: 10,
		user:       &store.User{Username: "gy-test", Status: "pending"},
	}
	updated, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyPgDown})
	mm := updated.(Model)
	if mm.bodyScrollTop < 5 {
		t.Fatalf("PgDown only scrollTop=%d, want >= 5", mm.bodyScrollTop)
	}
	updated, _ = mm.handleKey(tea.KeyMsg{Type: tea.KeyHome})
	mm = updated.(Model)
	if mm.bodyScrollTop != 0 {
		t.Fatalf("Home scrollTop=%d, want 0", mm.bodyScrollTop)
	}
}
